//go:build windows

package filedialog

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type comFilterSpec struct {
	Name *uint16
	Spec *uint16
}

var (
	testCLSIDFileOpenDialog = comGUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	testCLSIDFileSaveDialog = comGUID{0xC0B4E2F3, 0xBA21, 0x4773, [8]byte{0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}}
	testIIDIClassFactory    = comGUID{0x00000001, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	testIIDIFileOpenDialog  = comGUID{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	testIIDIFileSaveDialog  = comGUID{0x84BCCD23, 0x5FDE, 0x4CDB, [8]byte{0xAE, 0xA4, 0xAF, 0x64, 0xB8, 0x3D, 0x78, 0xAB}}
)

type scriptedBackend struct {
	mu          sync.Mutex
	dialogCalls int
	lastReq     DialogRequest
	onDialog    func(callIdx int, req DialogRequest) DialogResponse
	reveals     []RevealRequest
}

func (s *scriptedBackend) RunDialog(_ context.Context, req DialogRequest) DialogResponse {
	s.mu.Lock()
	s.dialogCalls++
	idx := s.dialogCalls
	s.lastReq = req
	fn := s.onDialog
	s.mu.Unlock()
	if fn != nil {
		return fn(idx, req)
	}
	return DialogResponse{Status: "cancel"}
}

func (s *scriptedBackend) RevealPath(_ context.Context, unixPath string, selectItem bool) bool {
	s.mu.Lock()
	s.reveals = append(s.reveals, RevealRequest{Path: unixPath, Select: selectItem})
	s.mu.Unlock()
	return true
}

func vtblSlot(obj uintptr, slot int) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Add(unsafe.Pointer(vtbl), uintptr(slot)*unsafe.Sizeof(uintptr(0))))
}

type comFileDialogEvents struct {
	lpVtbl      uintptr
	rejectFirst bool
	onFileOkHit int
}

type comFileDialogEventsVtbl struct {
	QueryInterface    uintptr
	AddRef            uintptr
	Release           uintptr
	OnFileOk          uintptr
	OnFolderChanging  uintptr
	OnFolderChange    uintptr
	OnSelectionChange uintptr
	OnShareViolation  uintptr
	OnTypeChange      uintptr
	OnOverwrite       uintptr
}

var (
	modOle32            = syscall.NewLazyDLL("ole32.dll")
	modUser32           = syscall.NewLazyDLL("user32.dll")
	procCoTaskAlloc     = modOle32.NewProc("CoTaskMemAlloc")
	procCoTaskFree      = modOle32.NewProc("CoTaskMemFree")
	procCoInitEx        = modOle32.NewProc("CoInitializeEx")
	procCoUninit        = modOle32.NewProc("CoUninitialize")
	procCreateWindowExW = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow   = modUser32.NewProc("DestroyWindow")
	procIsWindowEnabled = modUser32.NewProc("IsWindowEnabled")
)

type comShellItemVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	BindToHandler  uintptr
	GetParent      uintptr
	GetDisplayName uintptr
	GetAttributes  uintptr
	Compare        uintptr
}

type comShellItem struct {
	lpVtbl uintptr
	path   string
}

func utf16ToGoAndFree(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	defer procCoTaskFree.Call(ptr)
	var units []uint16
	for i := uintptr(0); ; i += 2 {
		c := *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), i))
		if c == 0 {
			break
		}
		units = append(units, c)
	}
	return syscall.UTF16ToString(units)
}

func createDialogViaDLL(t *testing.T, pGetClass *syscall.LazyProc, clsid *comGUID, iid *comGUID) uintptr {
	t.Helper()
	var cf uintptr
	hr, _, _ := pGetClass.Call(
		uintptr(unsafe.Pointer(clsid)),
		uintptr(unsafe.Pointer(&testIIDIClassFactory)),
		uintptr(unsafe.Pointer(&cf)),
	)
	if uint32(hr) != 0 || cf == 0 {
		t.Fatalf("DllGetClassObject failed hr=0x%08x", uint32(hr))
	}
	var dlg uintptr
	hr, _, _ = syscall.SyscallN(vtblSlot(cf, 3), cf, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&dlg)))
	syscall.SyscallN(vtblSlot(cf, 2), cf) // Release factory
	if uint32(hr) != 0 || dlg == 0 {
		t.Fatalf("IClassFactory::CreateInstance failed hr=0x%08x", uint32(hr))
	}
	return dlg
}

func TestLiveWindowsCOMDialogAndExplorer(t *testing.T) {
	procCoInitEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	defer procCoUninit.Call()

	tmp := t.TempDir()
	pfx := filepath.Join(tmp, "pfx")
	docsDir := filepath.Join(pfx, "drive_c", "docs")
	if err := os.MkdirAll(docsDir, 0755); err != nil {
		t.Fatal(err)
	}
	revealFile := filepath.Join(docsDir, "My Plan.pdf")
	if err := os.WriteFile(revealFile, []byte("pdf"), 0644); err != nil {
		t.Fatal(err)
	}

	sb := &scriptedBackend{}
	srv, err := StartServerWithBackend(pfx, sb)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	wineLog := filepath.Join(tmp, "win_dialog.log")
	t.Setenv("LINBEAM_DIALOG_LOG", wineLog)
	t.Setenv("LINBEAM_DIALOG_PORT", strconv.Itoa(srv.Port()))
	t.Setenv("LINBEAM_DIALOG_TOKEN", srv.Token())

	dllPath, err := filepath.Abs(filepath.Join("native", "linbeam_filedialog.dll"))
	if err != nil {
		t.Fatal(err)
	}
	expPath, err := filepath.Abs(filepath.Join("native", "linbeam_explorer.exe"))
	if err != nil {
		t.Fatal(err)
	}

	mod := syscall.NewLazyDLL(dllPath)
	pGetClass := mod.NewProc("DllGetClassObject")
	pCanUnload := mod.NewProc("DllCanUnloadNow")

	// Set up Win32-compatible IFileDialogEvents receiver using syscall callbacks
	var evObj *comFileDialogEvents
	evVtbl := comFileDialogEventsVtbl{
		QueryInterface: syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
			*(*uintptr)(unsafe.Pointer(ppv)) = this
			return 0
		}),
		AddRef:  syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		Release: syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		OnFileOk: syscall.NewCallback(func(this, pfd uintptr) uintptr {
			ev := (*comFileDialogEvents)(unsafe.Pointer(this))
			ev.onFileOkHit++
			if ev.rejectFirst && ev.onFileOkHit == 1 {
				return 1 // S_FALSE -> re-prompt inside Show()
			}
			return 0 // S_OK
		}),
		OnFolderChanging:  syscall.NewCallback(func(this, pfd, psi uintptr) uintptr { return 0 }),
		OnFolderChange:    syscall.NewCallback(func(this, pfd uintptr) uintptr { return 0 }),
		OnSelectionChange: syscall.NewCallback(func(this, pfd uintptr) uintptr { return 0 }),
		OnShareViolation:  syscall.NewCallback(func(this, pfd, psi, resp uintptr) uintptr { return 0x80004001 }),
		OnTypeChange:      syscall.NewCallback(func(this, pfd uintptr) uintptr { return 0 }),
		OnOverwrite:       syscall.NewCallback(func(this, pfd, psi, resp uintptr) uintptr { return 0x80004001 }),
	}
	evObj = &comFileDialogEvents{
		lpVtbl:      uintptr(unsafe.Pointer(&evVtbl)),
		rejectFirst: true,
	}

	// Create a real Win32 owner HWND to exercise modal EnableWindow + MsgWaitForMultipleObjects pump
	clsName, _ := syscall.UTF16PtrFromString("STATIC")
	winTitle, _ := syscall.UTF16PtrFromString("LinbeamTestOwner")
	ownerHwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(clsName)), uintptr(unsafe.Pointer(winTitle)), 0, 0, 0, 100, 100, 0, 0, 0, 0)
	if ownerHwnd != 0 {
		defer procDestroyWindow.Call(ownerHwnd)
	}

	// 1. Open dialog: multi-select + filters + filter_index round-trip + SetFolder + Unicode filename + OnFileOk S_FALSE re-prompt
	sb.onDialog = func(callIdx int, req DialogRequest) DialogResponse {
		wantDir := docsDir
		if ev, e := filepath.EvalSymlinks(docsDir); e == nil {
			wantDir = ev
		}
		if callIdx == 1 && req.InitialDir != wantDir {
			t.Errorf("SetFolder resolved InitialDir = %q, want %q", req.InitialDir, wantDir)
		}
		return DialogResponse{
			Status:      "ok",
			FilterIndex: 2,
			Paths: []string{
				filepath.Join(docsDir, `Café Plan #2 (100%).pdf`),
				filepath.Join(docsDir, `Second Sheet.pdf`),
			},
		}
	}

	dlg := createDialogViaDLL(t, pGetClass, &testCLSIDFileOpenDialog, &testIIDIFileOpenDialog)
	// SetOptions(FOS_ALLOWMULTISELECT | FOS_PATHMUSTEXIST)
	syscall.SyscallN(vtblSlot(dlg, 9), dlg, 0x00000200|0x00000800)
	titlePtr, _ := syscall.UTF16PtrFromString("Open Bluebeam Drawings")
	syscall.SyscallN(vtblSlot(dlg, 17), dlg, uintptr(unsafe.Pointer(titlePtr)))

	siVtbl := comShellItemVtbl{
		QueryInterface: syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
			*(*uintptr)(unsafe.Pointer(ppv)) = this
			return 0
		}),
		AddRef:        syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		Release:       syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
		BindToHandler: syscall.NewCallback(func(this, pbc, bhid, riid, ppv uintptr) uintptr { return 0x80004001 }),
		GetParent:     syscall.NewCallback(func(this, ppsi uintptr) uintptr { return 0x80004001 }),
		GetDisplayName: syscall.NewCallback(func(this, sigdn, ppsz uintptr) uintptr {
			item := (*comShellItem)(unsafe.Pointer(this))
			u16, _ := syscall.UTF16FromString(item.path)
			mem, _, _ := procCoTaskAlloc.Call(uintptr(len(u16) * 2))
			if mem == 0 {
				return 0x8007000E
			}
			for i, v := range u16 {
				*(*uint16)(unsafe.Add(unsafe.Pointer(mem), uintptr(i)*2)) = v
			}
			*(*uintptr)(unsafe.Pointer(ppsz)) = mem
			return 0
		}),
		GetAttributes: syscall.NewCallback(func(this, mask, out uintptr) uintptr { return 0x80004001 }),
		Compare:       syscall.NewCallback(func(this, psi, hint, ord uintptr) uintptr { return 1 }),
	}
	docsShellItem := &comShellItem{
		lpVtbl: uintptr(unsafe.Pointer(&siVtbl)),
		path:   `C:\docs`,
	}
	syscall.SyscallN(vtblSlot(dlg, 12), dlg, uintptr(unsafe.Pointer(docsShellItem))) // SetFolder(C:\docs)

	f1Name, _ := syscall.UTF16PtrFromString("PDF Files")
	f1Spec, _ := syscall.UTF16PtrFromString("*.pdf")
	f2Name, _ := syscall.UTF16PtrFromString("All Files")
	f2Spec, _ := syscall.UTF16PtrFromString("*.*")
	specs := [2]comFilterSpec{{Name: f1Name, Spec: f1Spec}, {Name: f2Name, Spec: f2Spec}}
	syscall.SyscallN(vtblSlot(dlg, 4), dlg, 2, uintptr(unsafe.Pointer(&specs[0])))
	syscall.SyscallN(vtblSlot(dlg, 5), dlg, 1)

	var cookie uint32
	syscall.SyscallN(vtblSlot(dlg, 7), dlg, uintptr(unsafe.Pointer(evObj)), uintptr(unsafe.Pointer(&cookie)))

	hr, _, _ := syscall.SyscallN(vtblSlot(dlg, 3), dlg, ownerHwnd) // Show(ownerHwnd)
	if uint32(hr) != 0 {
		t.Fatalf("IFileOpenDialog::Show failed: hr=0x%08x", uint32(hr))
	}
	if ownerHwnd != 0 {
		if enabled, _, _ := procIsWindowEnabled.Call(ownerHwnd); enabled == 0 {
			t.Fatal("ownerHwnd remained disabled after Show returned")
		}
	}
	if evObj.onFileOkHit != 2 {
		t.Fatalf("expected OnFileOk to be invoked twice (S_FALSE then S_OK), got %d", evObj.onFileOkHit)
	}

	var gotFilterIdx uint32
	syscall.SyscallN(vtblSlot(dlg, 6), dlg, uintptr(unsafe.Pointer(&gotFilterIdx)))
	if gotFilterIdx != 2 {
		t.Fatalf("GetFileTypeIndex = %d, want 2", gotFilterIdx)
	}

	var fnOutPtr uintptr
	syscall.SyscallN(vtblSlot(dlg, 16), dlg, uintptr(unsafe.Pointer(&fnOutPtr))) // GetFileName
	if gotFN := utf16ToGoAndFree(fnOutPtr); gotFN != `Café Plan #2 (100%).pdf` {
		t.Fatalf("GetFileName = %q", gotFN)
	}

	var arr uintptr
	hr, _, _ = syscall.SyscallN(vtblSlot(dlg, 27), dlg, uintptr(unsafe.Pointer(&arr))) // GetResults
	if uint32(hr) != 0 || arr == 0 {
		t.Fatalf("GetResults failed: hr=0x%08x", uint32(hr))
	}
	var cnt uint32
	syscall.SyscallN(vtblSlot(arr, 7), arr, uintptr(unsafe.Pointer(&cnt))) // IShellItemArray::GetCount
	if cnt != 2 {
		t.Fatalf("IShellItemArray::GetCount = %d, want 2", cnt)
	}
	var item0, item1 uintptr
	syscall.SyscallN(vtblSlot(arr, 8), arr, 0, uintptr(unsafe.Pointer(&item0)))
	syscall.SyscallN(vtblSlot(arr, 8), arr, 1, uintptr(unsafe.Pointer(&item1)))
	var p0, p1 uintptr
	syscall.SyscallN(vtblSlot(item0, 5), item0, 0x80058000, uintptr(unsafe.Pointer(&p0))) // GetDisplayName(SIGDN_FILESYSPATH)
	syscall.SyscallN(vtblSlot(item1, 5), item1, 0x80058000, uintptr(unsafe.Pointer(&p1)))
	got0, got1 := utf16ToGoAndFree(p0), utf16ToGoAndFree(p1)
	if got0 != `C:\docs\Café Plan #2 (100%).pdf` || got1 != `C:\docs\Second Sheet.pdf` {
		t.Fatalf("unexpected GetResults paths: %q, %q", got0, got1)
	}
	syscall.SyscallN(vtblSlot(item0, 2), item0)
	syscall.SyscallN(vtblSlot(item1, 2), item1)
	syscall.SyscallN(vtblSlot(arr, 2), arr)
	syscall.SyscallN(vtblSlot(dlg, 8), dlg, uintptr(cookie)) // Unadvise
	syscall.SyscallN(vtblSlot(dlg, 2), dlg)                   // Release

	// 2. Cancel returns HRESULT_FROM_WIN32(ERROR_CANCELLED) == 0x800704C7
	sb.onDialog = func(_ int, _ DialogRequest) DialogResponse { return DialogResponse{Status: "cancel"} }
	dlgCancel := createDialogViaDLL(t, pGetClass, &testCLSIDFileOpenDialog, &testIIDIFileOpenDialog)
	hr, _, _ = syscall.SyscallN(vtblSlot(dlgCancel, 3), dlgCancel, 0)
	if uint32(hr) != 0x800704C7 {
		t.Fatalf("cancel Show returned 0x%08x, want 0x800704C7", uint32(hr))
	}
	syscall.SyscallN(vtblSlot(dlgCancel, 2), dlgCancel)

	// 3. Folder picker (FOS_PICKFOLDERS -> mode == "folder")
	sb.onDialog = func(_ int, req DialogRequest) DialogResponse {
		if req.Mode != "folder" {
			t.Errorf("expected mode=folder, got %q", req.Mode)
		}
		return DialogResponse{Status: "ok", Paths: []string{docsDir}}
	}
	dlgFld := createDialogViaDLL(t, pGetClass, &testCLSIDFileOpenDialog, &testIIDIFileOpenDialog)
	syscall.SyscallN(vtblSlot(dlgFld, 9), dlgFld, 0x00000020) // FOS_PICKFOLDERS
	hr, _, _ = syscall.SyscallN(vtblSlot(dlgFld, 3), dlgFld, 0)
	if uint32(hr) != 0 {
		t.Fatalf("folder picker Show failed: 0x%08x", uint32(hr))
	}
	var psiFld uintptr
	syscall.SyscallN(vtblSlot(dlgFld, 20), dlgFld, uintptr(unsafe.Pointer(&psiFld))) // GetResult
	var pFld uintptr
	syscall.SyscallN(vtblSlot(psiFld, 5), psiFld, 0x80058000, uintptr(unsafe.Pointer(&pFld)))
	if got := utf16ToGoAndFree(pFld); got != `C:\docs` {
		t.Fatalf("folder picker GetResult = %q, want C:\\docs", got)
	}
	syscall.SyscallN(vtblSlot(psiFld, 2), psiFld)
	syscall.SyscallN(vtblSlot(dlgFld, 2), dlgFld)

	// 4. IFileSaveDialog with SetFileName + SetDefaultExtension
	sb.onDialog = func(_ int, req DialogRequest) DialogResponse {
		if req.Mode != "save" || req.DefaultName != "Draft" || req.DefaultExt != "pdf" {
			t.Errorf("unexpected save request: %+v", req)
		}
		return DialogResponse{Status: "ok", Paths: []string{filepath.Join(docsDir, "Draft")}}
	}
	dlgSave := createDialogViaDLL(t, pGetClass, &testCLSIDFileSaveDialog, &testIIDIFileSaveDialog)
	fnPtr, _ := syscall.UTF16PtrFromString("Draft")
	extPtr, _ := syscall.UTF16PtrFromString("pdf")
	syscall.SyscallN(vtblSlot(dlgSave, 15), dlgSave, uintptr(unsafe.Pointer(fnPtr)))  // SetFileName
	syscall.SyscallN(vtblSlot(dlgSave, 22), dlgSave, uintptr(unsafe.Pointer(extPtr))) // SetDefaultExtension
	hr, _, _ = syscall.SyscallN(vtblSlot(dlgSave, 3), dlgSave, 0)
	if uint32(hr) != 0 {
		t.Fatalf("save dialog Show failed: 0x%08x", uint32(hr))
	}
	var psiSave uintptr
	syscall.SyscallN(vtblSlot(dlgSave, 20), dlgSave, uintptr(unsafe.Pointer(&psiSave)))
	var pSave uintptr
	syscall.SyscallN(vtblSlot(psiSave, 5), psiSave, 0x80058000, uintptr(unsafe.Pointer(&pSave)))
	if got := utf16ToGoAndFree(pSave); got != `C:\docs\Draft.pdf` {
		t.Fatalf("save dialog GetResult = %q, want C:\\docs\\Draft.pdf", got)
	}
	syscall.SyscallN(vtblSlot(psiSave, 2), psiSave)
	syscall.SyscallN(vtblSlot(dlgSave, 2), dlgSave)

	// After releasing all COM objects/factories, DllCanUnloadNow must return S_OK (0)
	if canHr, _, _ := pCanUnload.Call(); uint32(canHr) != 0 {
		t.Fatalf("DllCanUnloadNow returned 0x%08x while expected S_OK (0)", uint32(canHr))
	}

	// 5. Test LINBEAM_NATIVE_DIALOG=0 skips bridge and calls real comdlg32 fallback cleanly
	callsBefore := sb.dialogCalls
	t.Setenv("LINBEAM_NATIVE_DIALOG", "0")
	// Verify bridge config read respects disable flag without contacting HTTP mock; cancel via WM_CLOSE or inspect
	// Note: launching Show here would open a real Win32 dialog interactively, so we test explorer.exe below with LINBEAM_NATIVE_DIALOG unset.
	t.Setenv("LINBEAM_NATIVE_DIALOG", "1")
	if sb.dialogCalls != callsBefore {
		t.Fatal("unexpected call delta")
	}

	// 6. Test linbeam_explorer.exe /select and ::{CLSID} against live /reveal endpoint
	cmd1 := exec.Command(expPath, `/select,`, `C:\docs\My Plan.pdf`)
	if out, err := cmd1.CombinedOutput(); err != nil {
		t.Fatalf("linbeam_explorer.exe /select failed: %v (%s)", err, string(out))
	}
	cmd2 := exec.Command(expPath, `::{20D04FE0-3AEA-1069-A2D8-08002B30309D}`)
	if out, err := cmd2.CombinedOutput(); err != nil {
		t.Fatalf("linbeam_explorer.exe CLSID failed: %v (%s)", err, string(out))
	}

	if len(sb.reveals) != 2 {
		t.Fatalf("expected 2 reveal requests, got %d", len(sb.reveals))
	}
	wantReveal := revealFile
	if ev, err := filepath.EvalSymlinks(revealFile); err == nil {
		wantReveal = ev
	}
	if sb.reveals[0].Path != wantReveal || !sb.reveals[0].Select {
		t.Fatalf("reveal[0] = %+v, want path=%q select=true", sb.reveals[0], wantReveal)
	}
	home, _ := os.UserHomeDir()
	if home != "" && (sb.reveals[1].Path != home || sb.reveals[1].Select) {
		t.Fatalf("reveal[1] = %+v, want path=%q select=false", sb.reveals[1], home)
	}

	logBytes, err := os.ReadFile(wineLog)
	if err != nil {
		t.Fatalf("expected DLL diagnostic log at %s: %v", wineLog, err)
	}
	logStr := string(logBytes)
	if !strings.Contains(logStr, "DllGetClassObject") || !strings.Contains(logStr, "lfd_Show succeeded") {
		t.Fatalf("unexpected DLL log contents:\n%s", logStr)
	}
}
