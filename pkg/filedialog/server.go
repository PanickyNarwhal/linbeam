package filedialog

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// Backend executes native Linux file/folder dialogs and file-manager reveal actions.
type Backend interface {
	RunDialog(ctx context.Context, req DialogRequest) DialogResponse
	RevealPath(ctx context.Context, unixPath string, selectItem bool) bool
}

// Server exposes loopback endpoints (/dialog and /reveal) authenticated by a per-launch
// bearer token so Wine-hosted shims can trigger host desktop dialogs and Dolphin/Nautilus reveals.
type Server struct {
	winePrefix string
	backend    Backend
	token      string
	port       int
	listener   net.Listener
	httpSrv    *http.Server
}

// StartServer launches a loopback bridge server backed by the current platform's native backend.
func StartServer(winePrefix string) (*Server, error) {
	return StartServerWithBackend(winePrefix, newPlatformBackend())
}

// StartServerWithBackend launches a loopback bridge server with an explicit Backend implementation.
func StartServerWithBackend(winePrefix string, backend Backend) (*Server, error) {
	if backend == nil {
		return nil, errors.New("filedialog backend cannot be nil")
	}

	rawTok := make([]byte, 32)
	if _, err := rand.Read(rawTok); err != nil {
		return nil, fmt.Errorf("failed to generate dialog bridge token: %w", err)
	}
	token := hex.EncodeToString(rawTok)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to bind loopback dialog bridge: %w", err)
	}

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		return nil, errors.New("unexpected non-TCP listener address")
	}

	s := &Server{
		winePrefix: winePrefix,
		backend:    backend,
		token:      token,
		port:       tcpAddr.Port,
		listener:   ln,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/dialog", s.handleDialog)
	mux.HandleFunc("/reveal", s.handleReveal)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()

	return s, nil
}

// Port returns the ephemeral loopback port the bridge is listening on.
func (s *Server) Port() int {
	return s.port
}

// Token returns the secret per-session bearer token expected in X-Linbeam-Token.
func (s *Server) Token() string {
	return s.token
}

// Close shuts down the loopback listener and HTTP server.
func (s *Server) Close() error {
	if s.httpSrv != nil {
		return s.httpSrv.Close()
	}
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	got := r.Header.Get("X-Linbeam-Token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) handleDialog(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}

	var req DialogRequest
	limited := io.LimitReader(r.Body, 4*1024*1024)
	if err := json.NewDecoder(limited).Decode(&req); err != nil {
		http.Error(w, "invalid request JSON", http.StatusBadRequest)
		return
	}

	if req.Mode == "" {
		req.Mode = "open"
	}
	if req.Mode == "save" {
		req.Multiple = false
	}

	initDir, defName := ResolveInitialDir(s.winePrefix, req.InitialDir, req.DefaultName)
	resolvedReq := req
	resolvedReq.InitialDir = initDir
	resolvedReq.DefaultName = defName

	resp := s.backend.RunDialog(r.Context(), resolvedReq)
	if resp.Status == "" {
		resp.Status = "fallback"
	}

	if resp.Status == "ok" {
		var winePaths []string
		for _, unixP := range resp.Paths {
			if unixP == "" {
				continue
			}
			if resolvedReq.Mode == "save" && resolvedReq.DefaultExt != "" {
				unixP = AppendDefaultExt(unixP, resolvedReq.DefaultExt)
			}
			wp := UnixToWinePath(s.winePrefix, unixP)
			if wp != "" {
				winePaths = append(winePaths, wp)
			}
		}
		if len(winePaths) == 0 {
			resp.Status = "cancel"
			resp.Paths = nil
		} else {
			resp.Paths = winePaths
		}
	} else {
		resp.Paths = nil
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, FormatDialogResponse(resp))
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}

	var req RevealRequest
	limited := io.LimitReader(r.Body, 1*1024*1024)
	if err := json.NewDecoder(limited).Decode(&req); err != nil {
		http.Error(w, "invalid request JSON", http.StatusBadRequest)
		return
	}

	targetUnix := ""
	selectItem := req.Select

	trimmed := strings.TrimSpace(req.Path)
	if trimmed == "" || strings.HasPrefix(trimmed, "::") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			targetUnix = home
		} else {
			targetUnix = "/"
		}
		selectItem = false
	} else {
		targetUnix = WineToUnixPath(s.winePrefix, trimmed)
		if targetUnix == "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, "STATUS=fallback\n")
			return
		}
		// If the exact path does not exist, walk upward to nearest existing folder.
		if st, err := os.Stat(targetUnix); err != nil {
			selectItem = false
			curr := pathDirCompat(targetUnix)
			found := ""
			for curr != "" {
				if fst, ferr := os.Stat(curr); ferr == nil && fst.IsDir() {
					found = curr
					break
				}
				next := pathDirCompat(curr)
				if next == "" || next == curr {
					break
				}
				curr = next
			}
			if found == "" {
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = io.WriteString(w, "STATUS=fallback\n")
				return
			}
			targetUnix = found
		} else if st.IsDir() {
			selectItem = false
		}
	}

	ok := s.backend.RevealPath(r.Context(), targetUnix, selectItem)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if ok {
		_, _ = io.WriteString(w, "STATUS=ok\n")
	} else {
		_, _ = io.WriteString(w, "STATUS=fallback\n")
	}
}
