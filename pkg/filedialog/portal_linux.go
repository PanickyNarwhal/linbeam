//go:build linux

package filedialog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

type portalFilterRule struct {
	Type    uint32
	Pattern string
}

type portalFilter struct {
	Name  string
	Rules []portalFilterRule
}

type linuxBackend struct {
	zenityOnce sync.Once
	zenityMaj  int
}

func newPlatformBackend() Backend {
	return &linuxBackend{}
}

func (b *linuxBackend) RunDialog(ctx context.Context, req DialogRequest) DialogResponse {
	if resp, handled := runPortalDialog(ctx, req); handled {
		return resp
	}

	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP") + ":" + os.Getenv("XDG_SESSION_DESKTOP"))
	preferKDE := strings.Contains(desktop, "kde") || strings.Contains(desktop, "plasma")

	order := []string{"zenity", "kdialog"}
	if preferKDE {
		order = []string{"kdialog", "zenity"}
	}

	for _, tool := range order {
		switch tool {
		case "kdialog":
			if resp, handled := runKDialog(ctx, req); handled {
				return resp
			}
		case "zenity":
			if resp, handled := b.runZenity(ctx, req); handled {
				return resp
			}
		}
	}

	return DialogResponse{Status: "fallback"}
}

func (b *linuxBackend) RevealPath(ctx context.Context, unixPath string, selectItem bool) bool {
	if revealViaFileManager1(ctx, unixPath, selectItem) {
		return true
	}

	dirToOpen := unixPath
	if st, err := os.Stat(unixPath); err == nil && !st.IsDir() {
		dirToOpen = filepath.Dir(unixPath)
	}
	if xdgOpen, err := exec.LookPath("xdg-open"); err == nil {
		cmd := exec.Command(xdgOpen, dirToOpen)
		cmd.Env = cleanHostEnv()
		if err := cmd.Start(); err == nil {
			go func(c *exec.Cmd) { _ = c.Wait() }(cmd)
			return true
		}
	}
	return false
}

func runPortalDialog(ctx context.Context, req DialogRequest) (DialogResponse, bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return DialogResponse{}, false
	}
	defer conn.Close()

	obj := conn.Object("org.freedesktop.portal.desktop", dbus.ObjectPath("/org/freedesktop/portal/desktop"))

	var portalVer uint32 = 1
	if verVar, vErr := obj.GetProperty("org.freedesktop.portal.FileChooser.version"); vErr == nil {
		if v, ok := verVar.Value().(uint32); ok {
			portalVer = v
		}
	}

	// FileChooser folder picking via OpenFile(directory=true) requires portal version >= 3.
	if req.Mode == "folder" && portalVer < 3 {
		return DialogResponse{}, false
	}

	names := conn.Names()
	if len(names) == 0 {
		return DialogResponse{}, false
	}
	senderClean := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	tokBytes := make([]byte, 8)
	_, _ = rand.Read(tokBytes)
	handleToken := fmt.Sprintf("linbeam_%d_%s", os.Getpid(), hex.EncodeToString(tokBytes))
	expectedReqPath := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", senderClean, handleToken))

	sigCh := make(chan *dbus.Signal, 4)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	if err := conn.AddMatchSignal(
		dbus.WithMatchSender("org.freedesktop.portal.desktop"),
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	); err != nil {
		return DialogResponse{}, false
	}

	opts := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(handleToken),
		"modal":        dbus.MakeVariant(true),
	}
	if lbl := strings.TrimSpace(strings.ReplaceAll(req.OKLabel, "&", "")); lbl != "" {
		opts["accept_label"] = dbus.MakeVariant(lbl)
	}

	var portalFilters []portalFilter
	if req.Mode != "folder" && len(req.Filters) > 0 {
		for _, f := range req.Filters {
			pats := ParseFilterPatterns(f.Spec)
			if len(pats) == 0 {
				pats = []string{"*"}
			}
			var rules []portalFilterRule
			for _, pat := range pats {
				rules = append(rules, portalFilterRule{Type: 0, Pattern: pat})
			}
			portalFilters = append(portalFilters, portalFilter{
				Name:  cleanFilterLabel(f.Name),
				Rules: rules,
			})
		}
		opts["filters"] = dbus.MakeVariant(portalFilters)
		if req.FilterIndex >= 1 && req.FilterIndex <= len(portalFilters) {
			opts["current_filter"] = dbus.MakeVariant(portalFilters[req.FilterIndex-1])
		}
	}

	title := strings.TrimSpace(req.Title)
	method := "org.freedesktop.portal.FileChooser.OpenFile"

	switch req.Mode {
	case "folder":
		if title == "" {
			title = "Select Folder"
		}
		opts["directory"] = dbus.MakeVariant(true)
		if req.Multiple {
			opts["multiple"] = dbus.MakeVariant(true)
		}
		if req.InitialDir != "" && portalVer >= 3 {
			opts["current_folder"] = dbus.MakeVariant(append([]byte(req.InitialDir), 0))
		}
	case "save":
		method = "org.freedesktop.portal.FileChooser.SaveFile"
		if title == "" {
			title = "Save File"
		}
		if req.InitialDir != "" {
			opts["current_folder"] = dbus.MakeVariant(append([]byte(req.InitialDir), 0))
		}
		if base := filepath.Base(strings.TrimSpace(req.DefaultName)); base != "" && base != "." && base != "/" {
			opts["current_name"] = dbus.MakeVariant(base)
		}
	default:
		if title == "" {
			title = "Open File"
		}
		if req.Multiple {
			opts["multiple"] = dbus.MakeVariant(true)
		}
		if req.InitialDir != "" && portalVer >= 3 {
			opts["current_folder"] = dbus.MakeVariant(append([]byte(req.InitialDir), 0))
		}
	}

	var returnedReqPath dbus.ObjectPath
	call := obj.CallWithContext(ctx, method, 0, "", title, opts)
	if call.Err != nil {
		return DialogResponse{}, false
	}
	_ = call.Store(&returnedReqPath)

	activeReqPath := expectedReqPath
	if returnedReqPath != "" {
		activeReqPath = returnedReqPath
	}

	for {
		select {
		case <-ctx.Done():
			closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = conn.Object("org.freedesktop.portal.desktop", activeReqPath).CallWithContext(
				closeCtx, "org.freedesktop.portal.Request.Close", 0,
			)
			cancel()
			return DialogResponse{Status: "cancel"}, true

		case sig, ok := <-sigCh:
			if !ok || sig == nil {
				return DialogResponse{Status: "fallback"}, false
			}
			if sig.Path != expectedReqPath && sig.Path != activeReqPath {
				continue
			}
			if sig.Name != "org.freedesktop.portal.Request.Response" || len(sig.Body) < 2 {
				continue
			}

			code, _ := sig.Body[0].(uint32)
			if code != 0 {
				return DialogResponse{Status: "cancel"}, true
			}

			results, _ := sig.Body[1].(map[string]dbus.Variant)
			var unixPaths []string
			if uv, hasURIs := results["uris"]; hasURIs {
				if uris, ok := uv.Value().([]string); ok {
					for _, rawURI := range uris {
						if p, err := FileURIToUnixPath(rawURI); err == nil {
							unixPaths = append(unixPaths, p)
						}
					}
				}
			}
			if len(unixPaths) == 0 {
				return DialogResponse{Status: "cancel"}, true
			}

			selectedIdx := req.FilterIndex
			if cfv, hasCF := results["current_filter"]; hasCF {
				if label := extractPortalFilterName(cfv.Value()); label != "" {
					for i, pf := range portalFilters {
						if pf.Name == label {
							selectedIdx = i + 1
							break
						}
					}
				}
			}

			return DialogResponse{
				Status:      "ok",
				FilterIndex: selectedIdx,
				Paths:       unixPaths,
			}, true
		}
	}
}

func extractPortalFilterName(v interface{}) string {
	switch val := v.(type) {
	case portalFilter:
		return val.Name
	case []interface{}:
		if len(val) > 0 {
			if name, ok := val[0].(string); ok {
				return name
			}
		}
	}
	return ""
}

func revealViaFileManager1(ctx context.Context, unixPath string, selectItem bool) bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer conn.Close()

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	obj := conn.Object("org.freedesktop.FileManager1", dbus.ObjectPath("/org/freedesktop/FileManager1"))
	uri := UnixPathToFileURI(unixPath)
	method := "org.freedesktop.FileManager1.ShowFolders"
	if selectItem {
		if st, err := os.Stat(unixPath); err == nil && !st.IsDir() {
			method = "org.freedesktop.FileManager1.ShowItems"
		}
	}

	call := obj.CallWithContext(callCtx, method, 0, []string{uri}, "")
	return call.Err == nil
}

func runKDialog(ctx context.Context, req DialogRequest) (DialogResponse, bool) {
	bin, err := exec.LookPath("kdialog")
	if err != nil {
		return DialogResponse{}, false
	}

	var args []string
	if title := strings.TrimSpace(req.Title); title != "" {
		args = append(args, "--title", title)
	}

	startTarget := req.InitialDir
	if startTarget == "" {
		startTarget, _ = os.UserHomeDir()
	}

	switch req.Mode {
	case "folder":
		args = append(args, "--getexistingdirectory", startTarget)
	case "save":
		if req.DefaultName != "" {
			startTarget = filepath.Join(startTarget, filepath.Base(req.DefaultName))
		}
		args = append(args, "--getsavefilename", startTarget)
		if filterStr := FormatKDialogFilters(req.Filters); filterStr != "" {
			args = append(args, filterStr)
		}
	default:
		args = append(args, "--getopenfilename")
		if req.Multiple {
			args = append(args, "--multiple", "--separate-output")
		}
		args = append(args, startTarget)
		if filterStr := FormatKDialogFilters(req.Filters); filterStr != "" {
			args = append(args, filterStr)
		}
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = cleanHostEnv()
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return DialogResponse{Status: "cancel"}, true
		}
		return DialogResponse{}, false
	}

	paths := splitDialogLines(string(out))
	if len(paths) == 0 {
		return DialogResponse{Status: "cancel"}, true
	}
	return DialogResponse{Status: "ok", FilterIndex: req.FilterIndex, Paths: paths}, true
}

func (b *linuxBackend) runZenity(ctx context.Context, req DialogRequest) (DialogResponse, bool) {
	bin, err := exec.LookPath("zenity")
	if err != nil {
		return DialogResponse{}, false
	}

	args := []string{"--file-selection"}
	if title := strings.TrimSpace(req.Title); title != "" {
		args = append(args, "--title="+title)
	}
	if lbl := strings.TrimSpace(strings.ReplaceAll(req.OKLabel, "&", "")); lbl != "" {
		args = append(args, "--ok-label="+lbl)
	}

	startTarget := req.InitialDir
	switch req.Mode {
	case "folder":
		args = append(args, "--directory")
		if req.Multiple {
			args = append(args, "--multiple", "--separator=\n")
		}
		if startTarget != "" {
			args = append(args, "--filename="+strings.TrimRight(startTarget, "/")+"/")
		}
	case "save":
		args = append(args, "--save")
		if req.OverwritePrompt && !b.isZenity4OrNewer(bin) {
			args = append(args, "--confirm-overwrite")
		}
		if req.DefaultName != "" && startTarget != "" {
			args = append(args, "--filename="+filepath.Join(startTarget, filepath.Base(req.DefaultName)))
		} else if startTarget != "" {
			args = append(args, "--filename="+strings.TrimRight(startTarget, "/")+"/")
		} else if req.DefaultName != "" {
			args = append(args, "--filename="+filepath.Base(req.DefaultName))
		}
		args = append(args, FormatZenityFilters(req.Filters)...)
	default:
		if req.Multiple {
			args = append(args, "--multiple", "--separator=\n")
		}
		if startTarget != "" {
			args = append(args, "--filename="+strings.TrimRight(startTarget, "/")+"/")
		}
		args = append(args, FormatZenityFilters(req.Filters)...)
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = cleanHostEnv()
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && (exitErr.ExitCode() == 1 || exitErr.ExitCode() == 5) {
			return DialogResponse{Status: "cancel"}, true
		}
		return DialogResponse{}, false
	}

	paths := splitDialogLines(string(out))
	if len(paths) == 0 {
		return DialogResponse{Status: "cancel"}, true
	}
	return DialogResponse{Status: "ok", FilterIndex: req.FilterIndex, Paths: paths}, true
}

func (b *linuxBackend) isZenity4OrNewer(zenityBin string) bool {
	b.zenityOnce.Do(func() {
		cmd := exec.Command(zenityBin, "--version")
		cmd.Env = cleanHostEnv()
		if out, err := cmd.Output(); err == nil {
			ver := strings.TrimSpace(string(out))
			if dot := strings.IndexByte(ver, '.'); dot > 0 {
				ver = ver[:dot]
			}
			if maj, convErr := strconv.Atoi(ver); convErr == nil {
				b.zenityMaj = maj
			}
		}
	})
	return b.zenityMaj >= 4
}

func splitDialogLines(raw string) []string {
	var paths []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		p := strings.TrimSpace(line)
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

func cleanHostEnv() []string {
	raw := os.Environ()
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		idx := strings.IndexByte(item, '=')
		if idx <= 0 {
			continue
		}
		key := item[:idx]
		if strings.HasPrefix(key, "WINE") ||
			strings.HasPrefix(key, "PROTON") ||
			strings.HasPrefix(key, "STEAM_COMPAT") ||
			key == "LD_LIBRARY_PATH" ||
			key == "LD_PRELOAD" {
			continue
		}
		out = append(out, item)
	}
	return out
}
