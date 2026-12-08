package filedialog

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

type mockBackend struct {
	lastReq        DialogRequest
	dialogResp     DialogResponse
	revealCalled   bool
	lastRevealPath string
	lastSelect     bool
	revealResult   bool
}

func (m *mockBackend) RunDialog(_ context.Context, req DialogRequest) DialogResponse {
	m.lastReq = req
	return m.dialogResp
}

func (m *mockBackend) RevealPath(_ context.Context, unixPath string, selectItem bool) bool {
	m.revealCalled = true
	m.lastRevealPath = unixPath
	m.lastSelect = selectItem
	return m.revealResult
}

func TestWineToUnixPath(t *testing.T) {
	pfx := filepath.Join(t.TempDir(), "pfx")
	driveC := filepath.Join(pfx, "drive_c")
	if err := os.MkdirAll(driveC, 0755); err != nil {
		t.Fatal(err)
	}

	if got := WineToUnixPath(pfx, `Z:\home\isaac\drawing.pdf`); got != "/home/isaac/drawing.pdf" {
		t.Fatalf("Z: path = %q, want /home/isaac/drawing.pdf", got)
	}
	if got := WineToUnixPath(pfx, `\\?\Z:\home\isaac\drawing.pdf`); got != "/home/isaac/drawing.pdf" {
		t.Fatalf("\\\\?\\Z: path = %q, want /home/isaac/drawing.pdf", got)
	}
	if got := WineToUnixPath(pfx, `Z:\`); got != "/" {
		t.Fatalf("Z:\\ = %q, want /", got)
	}
	if got := WineToUnixPath(pfx, `::{20D04FE0-3AEA-1069-A2D8-08002B30309D}`); got != "" {
		t.Fatalf("CLSID path = %q, want empty", got)
	}
	if got := WineToUnixPath(pfx, ""); got != "" {
		t.Fatalf("empty path = %q, want empty", got)
	}

	wantC := filepath.Join(driveC, "Program Files", "Bluebeam")
	if resolvedC, err := filepath.EvalSymlinks(driveC); err == nil {
		wantC = filepath.Join(resolvedC, "Program Files", "Bluebeam")
	}
	if got := WineToUnixPath(pfx, `C:\Program Files\Bluebeam`); got != wantC {
		t.Fatalf("C: path = %q, want %q", got, wantC)
	}

	// Test dosdevices mapping and ancestor symlink resolution when symlinks are supported
	dosDir := filepath.Join(pfx, "dosdevices")
	extDir := filepath.Join(t.TempDir(), "external_drive")
	if err := os.MkdirAll(dosDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(extDir, filepath.Join(dosDir, "d:")); err == nil {
		got := WineToUnixPath(pfx, `D:\Sets\MissingFolder\Sheet.pdf`)
		want := filepath.Join(extDir, "Sets", "MissingFolder", "Sheet.pdf")
		if evalExt, e := filepath.EvalSymlinks(extDir); e == nil {
			want = filepath.Join(evalExt, "Sets", "MissingFolder", "Sheet.pdf")
		}
		if got != want {
			t.Fatalf("D: dosdevices path = %q, want %q", got, want)
		}
	}
}

func TestResolveInitialDir(t *testing.T) {
	tmp := t.TempDir()
	pfx := filepath.Join(tmp, "pfx")
	existingSub := filepath.Join(pfx, "drive_c", "Projects", "Active")
	if err := os.MkdirAll(existingSub, 0755); err != nil {
		t.Fatal(err)
	}

	// Non-existent nested folder walks upward to existingSub
	dir, name := ResolveInitialDir(pfx, `C:\Projects\Active\Missing1\Missing2`, "Plan.pdf")
	wantDir := existingSub
	if eval, err := filepath.EvalSymlinks(existingSub); err == nil {
		wantDir = eval
	}
	if dir != wantDir || name != "Plan.pdf" {
		t.Fatalf("walk-up got (%q, %q), want (%q, %q)", dir, name, wantDir, "Plan.pdf")
	}

	// Directory embedded in DefaultName when InitialDir is empty
	dir2, name2 := ResolveInitialDir(pfx, "", `C:\Projects\Active\NewSheet.pdf`)
	if dir2 != wantDir || name2 != "NewSheet.pdf" {
		t.Fatalf("embedded dir got (%q, %q), want (%q, %q)", dir2, name2, wantDir, "NewSheet.pdf")
	}

	// Empty initial dir defaults to user home
	dir3, name3 := ResolveInitialDir(pfx, "", "Blank.pdf")
	home, _ := os.UserHomeDir()
	if home != "" && dir3 != home {
		t.Fatalf("empty initial dir = %q, want home %q", dir3, home)
	}
	if name3 != "Blank.pdf" {
		t.Fatalf("default name = %q, want Blank.pdf", name3)
	}
}

func TestUnixToWinePath(t *testing.T) {
	pfx := filepath.Join(t.TempDir(), "pfx")
	driveC := filepath.Join(pfx, "drive_c")
	if err := os.MkdirAll(driveC, 0755); err != nil {
		t.Fatal(err)
	}

	if got := UnixToWinePath(pfx, "/home/isaac/Plan #1.pdf"); got != `Z:\home\isaac\Plan #1.pdf` {
		t.Fatalf("host unix path = %q", got)
	}
	if got := UnixToWinePath(pfx, "/"); got != `Z:\` {
		t.Fatalf("root unix path = %q", got)
	}

	inPrefix := filepath.Join(driveC, "users", "steamuser", "Desktop", "a.pdf")
	if got := UnixToWinePath(pfx, inPrefix); got != `C:\users\steamuser\Desktop\a.pdf` {
		t.Fatalf("drive_c path = %q", got)
	}
}

func TestAppendDefaultExt(t *testing.T) {
	cases := []struct {
		in   string
		ext  string
		want string
	}{
		{"/home/user/Drawing", "pdf", "/home/user/Drawing.pdf"},
		{"/home/user/Drawing", ".bpx", "/home/user/Drawing.bpx"},
		{"/home/user/Drawing.pdf", "pdf", "/home/user/Drawing.pdf"},
		{"/home/user/Drawing.v2.DXF", "pdf", "/home/user/Drawing.v2.DXF"},
		{"/home/user/Drawing", "", "/home/user/Drawing"},
	}
	for _, tc := range cases {
		if got := AppendDefaultExt(tc.in, tc.ext); got != tc.want {
			t.Errorf("AppendDefaultExt(%q, %q) = %q, want %q", tc.in, tc.ext, got, tc.want)
		}
	}
}

func TestFilterFormatting(t *testing.T) {
	gotPats := ParseFilterPatterns("*.pdf;*.PDF; *.bpx ; *.*")
	wantPats := []string{"*.pdf", "*.PDF", "*.bpx", "*.BPX", "*"}
	if !reflect.DeepEqual(gotPats, wantPats) {
		t.Fatalf("ParseFilterPatterns = %#v, want %#v", gotPats, wantPats)
	}

	filters := []FilterSpec{
		{Name: "PDF Documents|Adobe", Spec: "*.pdf"},
		{Name: "All Files", Spec: "*.*"},
	}
	if kd := FormatKDialogFilters(filters); kd != "PDF Documents-Adobe (*.pdf *.PDF);;All Files (*)" {
		t.Fatalf("FormatKDialogFilters = %q", kd)
	}
	zn := FormatZenityFilters(filters)
	wantZn := []string{
		"--file-filter=PDF Documents-Adobe | *.pdf *.PDF",
		"--file-filter=All Files | *",
	}
	if !reflect.DeepEqual(zn, wantZn) {
		t.Fatalf("FormatZenityFilters = %#v, want %#v", zn, wantZn)
	}
}

func TestURIAndDialogResponseEncoding(t *testing.T) {
	p, err := FileURIToUnixPath("file:///home/isaac/My%20Plans/Sheet%20%232.pdf")
	if err != nil {
		t.Fatalf("FileURIToUnixPath failed: %v", err)
	}
	if p != "/home/isaac/My Plans/Sheet #2.pdf" {
		t.Fatalf("FileURIToUnixPath = %q", p)
	}
	if _, err := FileURIToUnixPath("https://example.com/a.pdf"); err == nil {
		t.Fatal("expected non-file URI to be rejected")
	}

	raw := FormatDialogResponse(DialogResponse{
		Status:      "ok",
		FilterIndex: 2,
		Paths:       []string{`Z:\home\user\Café Plan #2 (100%) "v1".pdf`},
	})
	if strings.Contains(raw, "+") {
		t.Fatalf("FormatDialogResponse must use %%20 instead of '+': %q", raw)
	}
	if !strings.Contains(raw, "STATUS=ok\nFILTER_INDEX=2\nPATH=Z%3A%5Chome%5Cuser%5CCaf%C3%A9%20Plan%20%232%20%28100%25%29%20%22v1%22.pdf\n") {
		t.Fatalf("unexpected encoded response:\n%s", raw)
	}
}

func TestServerAuthDialogAndReveal(t *testing.T) {
	tmp := t.TempDir()
	pfx := filepath.Join(tmp, "pfx")
	existingDir := filepath.Join(pfx, "drive_c", "work")
	if err := os.MkdirAll(existingDir, 0755); err != nil {
		t.Fatal(err)
	}
	existingFile := filepath.Join(existingDir, "sample.pdf")
	if err := os.WriteFile(existingFile, []byte("pdf"), 0644); err != nil {
		t.Fatal(err)
	}

	mb := &mockBackend{}
	srv, err := StartServerWithBackend(pfx, mb)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	baseURL := "http://127.0.0.1:" + itoa(srv.Port())

	// 1. Auth checks
	resp, err := http.Post(baseURL+"/dialog", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", resp.StatusCode)
	}

	getReq, _ := http.NewRequest(http.MethodGet, baseURL+"/dialog", nil)
	getReq.Header.Set("X-Linbeam-Token", srv.Token())
	resp, err = http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 on GET, got %d", resp.StatusCode)
	}

	postJSON := func(endpoint string, payload any) string {
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, baseURL+endpoint, bytes.NewReader(b))
		req.Header.Set("X-Linbeam-Token", srv.Token())
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%s returned HTTP %d", endpoint, r.StatusCode)
		}
		out, _ := io.ReadAll(r.Body)
		gotLen := r.Header.Get("Content-Length")
		if gotLen != strconv.Itoa(len(out)) {
			t.Fatalf("%s Content-Length = %q, want %d", endpoint, gotLen, len(out))
		}
		return string(out)
	}

	// 2. Open dialog (multi)
	mb.dialogResp = DialogResponse{
		Status:      "ok",
		FilterIndex: 1,
		Paths:       []string{existingFile, "/home/isaac/sheet 2.pdf"},
	}
	out := postJSON("/dialog", DialogRequest{Mode: "open", Multiple: true, InitialDir: `C:\work`})
	if !strings.Contains(out, "STATUS=ok\n") || !strings.Contains(out, "PATH=C%3A%5Cwork%5Csample.pdf\n") || !strings.Contains(out, "PATH=Z%3A%5Chome%5Cisaac%5Csheet%202.pdf\n") {
		t.Fatalf("unexpected open response:\n%s", out)
	}

	// 3. Save dialog auto-appends default_ext and forces single select
	mb.dialogResp = DialogResponse{
		Status:      "ok",
		FilterIndex: 1,
		Paths:       []string{filepath.Join(existingDir, "Exported")},
	}
	out = postJSON("/dialog", DialogRequest{Mode: "save", Multiple: true, DefaultExt: "pdf"})
	if mb.lastReq.Multiple {
		t.Fatal("save dialog should normalize multiple=false")
	}
	if !strings.Contains(out, "PATH=C%3A%5Cwork%5CExported.pdf\n") {
		t.Fatalf("expected default_ext appended in save response:\n%s", out)
	}

	// 4. Cancel & Fallback
	mb.dialogResp = DialogResponse{Status: "cancel"}
	if out = postJSON("/dialog", DialogRequest{Mode: "folder"}); out != "STATUS=cancel\n" {
		t.Fatalf("unexpected cancel output: %q", out)
	}
	mb.dialogResp = DialogResponse{Status: "fallback"}
	if out = postJSON("/dialog", DialogRequest{Mode: "open"}); out != "STATUS=fallback\n" {
		t.Fatalf("unexpected fallback output: %q", out)
	}

	// 5. Reveal checks
	mb.revealResult = true
	if out = postJSON("/reveal", RevealRequest{Path: `C:\work\sample.pdf`, Select: true}); out != "STATUS=ok\n" {
		t.Fatalf("reveal file output = %q", out)
	}
	expectedFile := existingFile
	if ev, err := filepath.EvalSymlinks(existingFile); err == nil {
		expectedFile = ev
	}
	if !mb.revealCalled || !mb.lastSelect || mb.lastRevealPath != expectedFile {
		t.Fatalf("unexpected reveal state: called=%v select=%v path=%q want=%q", mb.revealCalled, mb.lastSelect, mb.lastRevealPath, expectedFile)
	}

	// Missing leaf walks up to existingDir with select=false
	_ = postJSON("/reveal", RevealRequest{Path: `C:\work\nonexistent\deep\file.pdf`, Select: true})
	expectedDir := existingDir
	if ev, err := filepath.EvalSymlinks(existingDir); err == nil {
		expectedDir = ev
	}
	if mb.lastSelect || mb.lastRevealPath != expectedDir {
		t.Fatalf("missing file reveal got select=%v path=%q want (false, %q)", mb.lastSelect, mb.lastRevealPath, expectedDir)
	}

	// CLSID maps to user home dir with select=false
	_ = postJSON("/reveal", RevealRequest{Path: `::{20D04FE0-3AEA-1069-A2D8-08002B30309D}`, Select: true})
	home, _ := os.UserHomeDir()
	if home != "" && runtime.GOOS != "js" && (mb.lastSelect || mb.lastRevealPath != home) {
		t.Fatalf("CLSID reveal got select=%v path=%q want (false, %q)", mb.lastSelect, mb.lastRevealPath, home)
	}
}

func TestEnsurePrefixBinariesAndConfig(t *testing.T) {
	tmp := t.TempDir()
	driveC := filepath.Join(tmp, "drive_c")
	revuDir := filepath.Join(driveC, "Program Files", "Bluebeam Software", "Bluebeam Revu", "21", "Revu")
	if err := os.MkdirAll(revuDir, 0755); err != nil {
		t.Fatal(err)
	}

	if err := EnsurePrefixBinaries(driveC, revuDir); err != nil {
		t.Fatalf("EnsurePrefixBinaries failed: %v", err)
	}

	dllBytes, err := os.ReadFile(filepath.Join(driveC, "windows", "system32", "linbeam_filedialog.dll"))
	if err != nil || len(dllBytes) < 1024 || dllBytes[0] != 'M' || dllBytes[1] != 'Z' {
		t.Fatalf("expected valid MZ PE DLL, got err=%v len=%d", err, len(dllBytes))
	}

	expBytes, err := os.ReadFile(filepath.Join(revuDir, "explorer.exe"))
	if err != nil || len(expBytes) < 1024 || expBytes[0] != 'M' || expBytes[1] != 'Z' {
		t.Fatalf("expected valid MZ PE EXE, got err=%v len=%d", err, len(expBytes))
	}

	// Calling again should be an idempotent no-op
	if err := EnsurePrefixBinaries(driveC, revuDir); err != nil {
		t.Fatalf("second EnsurePrefixBinaries failed: %v", err)
	}

	cfgPath, err := WriteBridgeConfig(driveC, 41234, "abc123")
	if err != nil {
		t.Fatalf("WriteBridgeConfig failed: %v", err)
	}
	cfgData, _ := os.ReadFile(cfgPath)
	if string(cfgData) != "41234\nabc123\n" {
		t.Fatalf("unexpected bridge cfg content: %q", string(cfgData))
	}
}

func TestPortalBusNameCaseSensitivity(t *testing.T) {
	data, err := os.ReadFile("portal_linux.go")
	if err != nil {
		t.Fatalf("failed to read portal_linux.go: %v", err)
	}
	src := string(data)
	if !strings.Contains(src, `"org.freedesktop.portal.Desktop"`) {
		t.Fatalf("portal_linux.go must use capital-D org.freedesktop.portal.Desktop bus name")
	}
	// Strip valid lowercase object paths (/org/freedesktop/portal/desktop...) before checking bus name typos.
	stripped := strings.ReplaceAll(src, "/org/freedesktop/portal/desktop", "")
	if strings.Contains(stripped, "org.freedesktop.portal.desktop") {
		t.Fatalf("portal_linux.go still contains lowercase org.freedesktop.portal.desktop bus name")
	}
}

func TestDiagnosticLogging(t *testing.T) {
	t.Cleanup(func() { ResetLog("") })

	logFile := filepath.Join(t.TempDir(), "nested", "filedialog.log")
	ResetLog(logFile)
	if LogPath() != logFile {
		t.Fatalf("LogPath = %q, want %q", LogPath(), logFile)
	}

	Logf("hello %s=%d", "port", 12345)
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("failed to read log file: %v", err)
	}
	if !strings.Contains(string(data), "hello port=12345\n") {
		t.Fatalf("unexpected log contents: %q", string(data))
	}

	// Resetting to empty disables logging without touching the prior file.
	ResetLog("")
	if LogPath() != "" {
		t.Fatalf("expected empty LogPath after ResetLog(\"\"), got %q", LogPath())
	}
	Logf("should not be appended")
	after, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("failed to re-read log file: %v", err)
	}
	if strings.Contains(string(after), "should not be appended") {
		t.Fatalf("Logf wrote after ResetLog(\"\"): %q", string(after))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
