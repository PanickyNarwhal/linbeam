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

const (
	portalBusName = "org.freedesktop.portal.Desktop"
	portalObjPath = dbus.ObjectPath("/org/freedesktop/portal/desktop")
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
		Logf("RunDialog handled by portal status=%s paths=%d", resp.Status, len(resp.Paths))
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
				Logf("RunDialog handled by kdialog status=%s paths=%d", resp.Status, len(resp.Paths))
				return resp
			}
		case "zenity":
			if resp, handled := b.runZenity(ctx, req); handled {
				Logf("RunDialog handled by zenity status=%s paths=%d", resp.Status, len(resp.Paths))
				return resp
			}
		}
	}

	Logf("all native dialog backends failed; returning fallback")
	return DialogResponse{Status: "fallback"}
}

func (b *linuxBackend) RevealPath(ctx context.Context, unixPath string, selectItem bool) bool {
	if revealViaFileManager1(ctx, unixPath, selectItem) {
		Logf("RevealPath handled by FileManager1 path=%q select=%v", unixPath, selectItem)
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
			Logf("RevealPath handled by xdg-open dir=%q", dirToOpen)
			return true
		} else {
			Logf("xdg-open failed for %q: %v", dirToOpen, err)
		}
	} else {
		Logf("xdg-open not found in PATH for %q: %v", dirToOpen, err)
	}
	return false
}

func runPortalDialog(ctx context.Context, req DialogRequest) (DialogResponse, bool) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		Logf("portal ConnectSessionBus failed: %v", err)
		return DialogResponse{}, false
	}
	defer conn.Close()

	obj := conn.Object(portalBusName, portalObjPath)

	var portalVer uint32 = 1
	if verVar, vErr := obj.GetProperty("org.freedesktop.portal.FileChooser.version"); vErr == nil {
		if v, ok := verVar.Value().(uint32); ok {
			portalVer = v
		}
	} else {
		Logf("portal GetProperty FileChooser.version failed (defaulting to 1): %v", vErr)
	}

	// FileChooser folder picking via OpenFile(directory=true) requires portal version >= 3.
	if req.Mode == "folder" && portalVer < 3 {
		Logf("portal FileChooser.version=%d < 3; folder mode skipped", portalVer)
		return DialogResponse{}, false
	}

	names := conn.Names()
	if len(names) == 0 {
		Logf("portal session bus returned no unique connection name")
		return DialogResponse{}, false
	}
	senderClean := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")

	sigCh := make(chan *dbus.Signal, 4)
	conn.Signal(sigCh)
	defer conn.RemoveSignal(sigCh)

	opts := map[string]dbus.Variant{
		"modal": dbus.MakeVariant(true),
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
		if base := filepath.Base(strings.TrimSpace(req.DefaultName)); base != "" && base != "." && base != "/" && !strings.ContainsAny(base, "*?") {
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

	invokePortal := func(srcOpts map[string]dbus.Variant) (dbus.ObjectPath, dbus.ObjectPath, error) {
		tokBytes := make([]byte, 8)
		_, _ = rand.Read(tokBytes)
		handleToken := fmt.Sprintf("linbeam_%d_%s", os.Getpid(), hex.EncodeToString(tokBytes))
		expectedReqPath := dbus.ObjectPath(fmt.Sprintf("/org/freedesktop/portal/desktop/request/%s/%s", senderClean, handleToken))

		if mErr := conn.AddMatchSignal(
			dbus.WithMatchObjectPath(expectedReqPath),
			dbus.WithMatchInterface("org.freedesktop.portal.Request"),
			dbus.WithMatchMember("Response"),
		); mErr != nil {
			return "", "", fmt.Errorf("AddMatchSignal(%s): %w", expectedReqPath, mErr)
		}

		attemptOpts := make(map[string]dbus.Variant, len(srcOpts)+1)
		for k, v := range srcOpts {
			attemptOpts[k] = v
		}
		attemptOpts["handle_token"] = dbus.MakeVariant(handleToken)

		var returnedReqPath dbus.ObjectPath
		call := obj.CallWithContext(ctx, method, 0, "", title, attemptOpts)
		if call.Err != nil {
			return expectedReqPath, "", call.Err
		}
		_ = call.Store(&returnedReqPath)
		return expectedReqPath, returnedReqPath, nil
	}

	expectedReqPath, returnedReqPath, callErr := invokePortal(opts)
	if callErr != nil {
		Logf("portal call %s failed (ver=%d filters=%d dir=%q): %v", method, portalVer, len(portalFilters), req.InitialDir, callErr)
		if _, hasFilters := opts["filters"]; hasFilters || opts["current_filter"].Value() != nil {
			noFilterOpts := make(map[string]dbus.Variant, len(opts))
			for k, v := range opts {
				if k == "filters" || k == "current_filter" {
					continue
				}
				noFilterOpts[k] = v
			}
			expectedReqPath, returnedReqPath, callErr = invokePortal(noFilterOpts)
			Logf("portal retry without filters %s err=%v", method, callErr)
		}
		if callErr != nil {
			return DialogResponse{}, false
		}
	}

	activeReqPath := expectedReqPath
	if returnedReqPath != "" {
		activeReqPath = returnedReqPath
		if returnedReqPath != expectedReqPath {
			if mErr := conn.AddMatchSignal(
				dbus.WithMatchObjectPath(returnedReqPath),
				dbus.WithMatchInterface("org.freedesktop.portal.Request"),
				dbus.WithMatchMember("Response"),
			); mErr != nil {
				Logf("portal AddMatchSignal returned path %s failed: %v", returnedReqPath, mErr)
			}
		}
	}

	for {
		select {
		case <-ctx.Done():
			closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = conn.Object(portalBusName, activeReqPath).CallWithContext(
				closeCtx, "org.freedesktop.portal.Request.Close", 0,
			)
			cancel()
			Logf("portal context cancelled; closed %s", activeReqPath)
			return DialogResponse{Status: "cancel"}, true

		case sig, ok := <-sigCh:
			if !ok || sig == nil {
				Logf("portal signal channel closed unexpectedly")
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
				Logf("portal Response code=%d -> cancel", code)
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
				Logf("portal Response code=0 with 0 uris -> cancel")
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

			Logf("portal Response code=0 paths=%d filter_index=%d", len(unixPaths), selectedIdx)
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
		Logf("FileManager1 ConnectSessionBus failed: %v", err)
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
	if call.Err != nil {
		Logf("FileManager1 %s(%s) failed: %v", method, uri, call.Err)
		return false
	}
	return true
}

func runKDialog(ctx context.Context, req DialogRequest) (DialogResponse, bool) {
	bin, err := exec.LookPath("kdialog")
	if err != nil {
		Logf("kdialog not found in PATH")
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
		if base := filepath.Base(strings.TrimSpace(req.DefaultName)); base != "" && base != "." && base != "/" && !strings.ContainsAny(base, "*?") {
			startTarget = filepath.Join(startTarget, base)
		}
		args = append(args, "--getsavefilename", startTarget)
		if filterStr := FormatKDialogFilters(req.Filters); filterStr != "" {
			args = append(args, filterStr)
		}
	default:
		if req.Multiple {
			args = append(args, "--multiple", "--separate-output")
		}
		args = append(args, "--getopenfilename", startTarget)
		if filterStr := FormatKDialogFilters(req.Filters); filterStr != "" {
			args = append(args, filterStr)
		}
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = cleanHostEnv()
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == 1 {
				return DialogResponse{Status: "cancel"}, true
			}
			Logf("kdialog failed exit=%d stderr=%q", exitErr.ExitCode(), strings.TrimSpace(string(exitErr.Stderr)))
		} else {
			Logf("kdialog execution failed: %v", err)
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
		Logf("zenity not found in PATH")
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
		defBase := filepath.Base(strings.TrimSpace(req.DefaultName))
		hasDefName := defBase != "" && defBase != "." && defBase != "/" && !strings.ContainsAny(defBase, "*?")
		if hasDefName && startTarget != "" {
			args = append(args, "--filename="+filepath.Join(startTarget, defBase))
		} else if startTarget != "" {
			args = append(args, "--filename="+strings.TrimRight(startTarget, "/")+"/")
		} else if hasDefName {
			args = append(args, "--filename="+defBase)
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
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == 1 || exitErr.ExitCode() == 5 {
				return DialogResponse{Status: "cancel"}, true
			}
			Logf("zenity failed exit=%d stderr=%q", exitErr.ExitCode(), strings.TrimSpace(string(exitErr.Stderr)))
		} else {
			Logf("zenity execution failed: %v", err)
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
			key == "LD_PRELOAD" ||
			key == "APPIMAGE" ||
			key == "APPDIR" ||
			key == "OWD" ||
			key == "ARGV0" ||
			key == "QT_PLUGIN_PATH" ||
			key == "QML2_IMPORT_PATH" ||
			key == "GTK_PATH" ||
			key == "GDK_PIXBUF_MODULE_FILE" ||
			key == "GSETTINGS_SCHEMA_DIR" {
			continue
		}
		out = append(out, item)
	}
	return out
}
