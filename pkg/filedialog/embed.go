package filedialog

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed native/linbeam_filedialog.dll
var embeddedDialogDLL []byte

//go:embed native/linbeam_explorer.exe
var embeddedExplorerEXE []byte

// EnsureDialogDLL deploys linbeam_filedialog.dll into drive_c/windows/system32/
// if missing or outdated.
func EnsureDialogDLL(driveC string) error {
	if driveC == "" {
		return fmt.Errorf("drive_c path is empty")
	}
	dllPath := filepath.Join(driveC, "windows", "system32", "linbeam_filedialog.dll")
	return writeFileIfChanged(dllPath, embeddedDialogDLL, 0755)
}

// EnsurePrefixBinaries deploys both linbeam_filedialog.dll into system32 and
// the explorer.exe reveal shim into Revu's installation folder when present.
func EnsurePrefixBinaries(driveC, revuDir string) error {
	if err := EnsureDialogDLL(driveC); err != nil {
		return err
	}
	if revuDir != "" {
		if st, err := os.Stat(revuDir); err == nil && st.IsDir() {
			expPath := filepath.Join(revuDir, "explorer.exe")
			if err := writeFileIfChanged(expPath, embeddedExplorerEXE, 0755); err != nil {
				return err
			}
		}
	}
	return nil
}

// WriteBridgeConfig writes the local loopback port and bearer token into
// drive_c/windows/linbeam_dialog.cfg with 0600 permissions so Wine child processes
// can connect even if environment inheritance is altered.
func WriteBridgeConfig(driveC string, port int, token string) (string, error) {
	if driveC == "" {
		return "", fmt.Errorf("drive_c path is empty")
	}
	winDir := filepath.Join(driveC, "windows")
	if err := os.MkdirAll(winDir, 0755); err != nil {
		return "", err
	}
	cfgPath := filepath.Join(winDir, "linbeam_dialog.cfg")
	payload := fmt.Sprintf("%d\n%s\n", port, token)
	if err := os.WriteFile(cfgPath, []byte(payload), 0600); err != nil {
		return "", err
	}
	return cfgPath, nil
}

func writeFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, data, perm)
}
