package filedialog

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// FilterSpec describes a Windows common dialog file type filter (e.g., "PDF Files (*.pdf)" -> "*.pdf").
type FilterSpec struct {
	Name string `json:"name"`
	Spec string `json:"spec"`
}

// DialogRequest captures the parameters sent from linbeam_filedialog.dll to the host bridge.
type DialogRequest struct {
	Mode            string       `json:"mode"`
	Multiple        bool         `json:"multiple"`
	OverwritePrompt bool         `json:"overwrite_prompt"`
	Title           string       `json:"title"`
	InitialDir      string       `json:"initial_dir"`
	DefaultName     string       `json:"default_name"`
	DefaultExt      string       `json:"default_ext"`
	OKLabel         string       `json:"ok_label"`
	FilterIndex     int          `json:"filter_index"`
	Filters         []FilterSpec `json:"filters"`
}

// DialogResponse holds the bridge outcome returned by the native portal/dialog backend.
type DialogResponse struct {
	Status      string   // "ok", "cancel", or "fallback"
	FilterIndex int      // 1-based selected filter index when available
	Paths       []string // Host Unix paths (converted to Wine paths before serializing)
}

// RevealRequest captures a folder or file reveal request from linbeam_explorer.exe.
type RevealRequest struct {
	Path   string `json:"path"`
	Select bool   `json:"select"`
}

// WineToUnixPath maps a Windows path inside a Wine/Proton prefix to a host Unix path.
// It resolves Wine's C:\user\... symlinks (such as Documents/Desktop) to their real host targets
// even when the leaf filename does not yet exist.
func WineToUnixPath(winePrefix, winPath string) string {
	s := strings.TrimSpace(winPath)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || strings.HasPrefix(s, "::") {
		return ""
	}
	if strings.HasPrefix(s, `\\?\`) || strings.HasPrefix(s, `//?/`) {
		rest := s[4:]
		if len(rest) >= 4 && (strings.EqualFold(rest[:4], `UNC\`) || strings.EqualFold(rest[:4], "UNC/")) {
			return ""
		}
		s = rest
	}

	slash := strings.ReplaceAll(s, `\`, `/`)
	if strings.HasPrefix(slash, "/") && !strings.HasPrefix(slash, "//") {
		cleaned := path.Clean(slash)
		return evalExistingAncestors(cleaned)
	}

	if len(slash) < 2 || slash[1] != ':' {
		return ""
	}
	drive := slash[0]
	if !((drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')) {
		return ""
	}

	rest := strings.TrimLeft(slash[2:], "/")
	var candidate string

	switch drive {
	case 'z', 'Z':
		if rest == "" {
			candidate = "/"
		} else {
			candidate = path.Clean("/" + rest)
		}
	case 'c', 'C':
		if winePrefix == "" {
			return ""
		}
		base := filepath.Join(winePrefix, "drive_c")
		if rest == "" {
			candidate = base
		} else {
			candidate = filepath.Join(base, filepath.FromSlash(rest))
		}
	default:
		if winePrefix == "" {
			return ""
		}
		dosLink := filepath.Join(winePrefix, "dosdevices", strings.ToLower(string(drive))+":")
		resolvedDrive, err := filepath.EvalSymlinks(dosLink)
		if err != nil {
			return ""
		}
		if rest == "" {
			candidate = resolvedDrive
		} else {
			candidate = filepath.Join(resolvedDrive, filepath.FromSlash(rest))
		}
	}

	return evalExistingAncestors(candidate)
}

func evalExistingAncestors(p string) string {
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "/") && filepath.Separator == '\\' {
		return p
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}

	// Walk upward until an existing ancestor resolves through symlinks, then reattach missing tail.
	isSlash := strings.ContainsRune(p, '/') && !strings.ContainsRune(p, filepath.Separator)
	var tail []string
	curr := p
	for {
		if _, err := os.Stat(curr); err == nil {
			if resolved, evalErr := filepath.EvalSymlinks(curr); evalErr == nil {
				curr = resolved
			}
			for i := len(tail) - 1; i >= 0; i-- {
				if isSlash {
					curr = path.Join(curr, tail[i])
				} else {
					curr = filepath.Join(curr, tail[i])
				}
			}
			return curr
		}
		parent := pathDirCompat(curr)
		if parent == "" || parent == curr {
			return p
		}
		base := pathBaseCompat(curr)
		if base != "" && base != "." {
			tail = append(tail, base)
		}
		curr = parent
	}
}

func pathDirCompat(p string) string {
	if strings.HasPrefix(p, "/") && filepath.Separator == '\\' {
		return path.Dir(p)
	}
	return filepath.Dir(p)
}

func pathBaseCompat(p string) string {
	if strings.HasPrefix(p, "/") && filepath.Separator == '\\' {
		return path.Base(p)
	}
	return filepath.Base(p)
}

func dirExists(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ResolveInitialDir translates a Windows initial directory and/or default filename into an
// existing host directory plus a clean default basename.
func ResolveInitialDir(winePrefix, initialDir, defaultName string) (dir string, fileName string) {
	dn := strings.TrimSpace(defaultName)
	if len(dn) >= 2 && dn[0] == '"' && dn[len(dn)-1] == '"' {
		dn = strings.TrimSpace(dn[1 : len(dn)-1])
	}

	rawDir := strings.TrimSpace(initialDir)
	if strings.ContainsAny(dn, `\/`) {
		norm := strings.ReplaceAll(dn, `\`, `/`)
		idx := strings.LastIndexByte(norm, '/')
		fileName = norm[idx+1:]
		if rawDir == "" {
			dirPart := norm[:idx]
			if strings.HasSuffix(dirPart, ":") {
				dirPart += "/"
			} else if dirPart == "" && strings.HasPrefix(norm, "/") {
				dirPart = "/"
			}
			rawDir = dirPart
		}
	} else {
		fileName = dn
	}

	if rawDir != "" && !strings.HasPrefix(rawDir, "::") {
		cand := WineToUnixPath(winePrefix, rawDir)
		for cand != "" {
			if dirExists(cand) {
				return cand, fileName
			}
			parent := pathDirCompat(cand)
			if parent == "" || parent == cand {
				break
			}
			cand = parent
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home, fileName
	}
	return "/", fileName
}

// UnixToWinePath converts a host Unix path to a Wine Windows path: paths inside
// <winePrefix>/drive_c become C:\... and all other host paths become Z:\... .
func UnixToWinePath(winePrefix, unixPath string) string {
	raw := strings.TrimSpace(unixPath)
	if raw == "" {
		return ""
	}
	slashPath := strings.ReplaceAll(raw, `\`, `/`)
	cleanedUnix := path.Clean(slashPath)
	resolvedUnix := evalExistingAncestors(cleanedUnix)

	if winePrefix != "" {
		driveC := filepath.Join(winePrefix, "drive_c")
		candidates := []string{filepath.Clean(driveC)}
		if evalDC, err := filepath.EvalSymlinks(driveC); err == nil && evalDC != candidates[0] {
			candidates = append(candidates, evalDC)
		}
		for _, dc := range candidates {
			for _, up := range []string{cleanedUnix, resolvedUnix} {
				if rel, ok := relInsidePrefix(dc, up); ok {
					if rel == "" || rel == "." {
						return `C:\`
					}
					return `C:\` + strings.ReplaceAll(rel, `/`, `\`)
				}
			}
		}
	}

	if cleanedUnix == "/" {
		return `Z:\`
	}
	return `Z:` + strings.ReplaceAll(cleanedUnix, `/`, `\`)
}

func relInsidePrefix(baseDir, targetPath string) (string, bool) {
	b := strings.TrimRight(strings.ReplaceAll(baseDir, `\`, `/`), "/")
	t := strings.ReplaceAll(targetPath, `\`, `/`)
	if b == "" {
		return "", false
	}
	if t == b {
		return ".", true
	}
	if strings.HasPrefix(t, b+"/") {
		return strings.TrimPrefix(t, b+"/"), true
	}
	return "", false
}

// AppendDefaultExt appends defaultExt when unixPath has no file extension yet.
func AppendDefaultExt(unixPath, defaultExt string) string {
	p := strings.TrimSpace(unixPath)
	ext := strings.TrimPrefix(strings.TrimSpace(defaultExt), ".")
	if p == "" || ext == "" {
		return unixPath
	}
	base := pathBaseCompat(p)
	if base == "" || base == "." || base == "/" {
		return unixPath
	}
	if filepath.Ext(base) != "" {
		return unixPath
	}
	return p + "." + ext
}

// ParseFilterPatterns splits semicolon-separated Windows filter specs into deduplicated globs,
// expanding lettered extensions to lowercase then uppercase for case-sensitive GTK/Qt pickers.
func ParseFilterPatterns(spec string) []string {
	parts := strings.Split(spec, ";")
	seen := make(map[string]bool)
	var out []string
	addUnique := func(pat string) {
		if pat == "" || seen[pat] {
			return
		}
		seen[pat] = true
		out = append(out, pat)
	}

	for _, raw := range parts {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if tok == "*.*" || tok == "*" {
			addUnique("*")
			continue
		}
		if hasASCIILetters(tok) {
			addUnique(strings.ToLower(tok))
			addUnique(strings.ToUpper(tok))
		} else {
			addUnique(tok)
		}
	}
	return out
}

func hasASCIILetters(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return true
		}
	}
	return false
}

func cleanFilterLabel(name string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(name), "|", "-")
	if cleaned == "" {
		return "Files"
	}
	return cleaned
}

// FormatKDialogFilters formats Windows FilterSpec slices for kdialog (e.g. "PDF Files (*.pdf *.PDF)").
func FormatKDialogFilters(filters []FilterSpec) string {
	if len(filters) == 0 {
		return ""
	}
	var sections []string
	for _, f := range filters {
		pats := ParseFilterPatterns(f.Spec)
		if len(pats) == 0 {
			pats = []string{"*"}
		}
		label := cleanFilterLabel(f.Name)
		sections = append(sections, fmt.Sprintf("%s (%s)", label, strings.Join(pats, " ")))
	}
	return strings.Join(sections, ";;")
}

// FormatZenityFilters formats Windows FilterSpec slices as zenity --file-filter arguments.
func FormatZenityFilters(filters []FilterSpec) []string {
	if len(filters) == 0 {
		return nil
	}
	var args []string
	for _, f := range filters {
		pats := ParseFilterPatterns(f.Spec)
		if len(pats) == 0 {
			pats = []string{"*"}
		}
		label := cleanFilterLabel(f.Name)
		args = append(args, fmt.Sprintf("--file-filter=%s | %s", label, strings.Join(pats, " ")))
	}
	return args
}

// FileURIToUnixPath converts a file:// URI returned by XDG portals to a host Unix path.
func FileURIToUnixPath(rawURI string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURI))
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(u.Scheme, "file") {
		return "", fmt.Errorf("unsupported URI scheme %q", u.Scheme)
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", fmt.Errorf("unsupported non-local file URI host %q", u.Host)
	}
	if u.Path == "" {
		return "", fmt.Errorf("empty file URI path")
	}
	return u.Path, nil
}

// UnixPathToFileURI formats an absolute Unix path as an escaped file:// URI for FileManager1.
func UnixPathToFileURI(unixPath string) string {
	slash := strings.ReplaceAll(strings.TrimSpace(unixPath), `\`, `/`)
	u := url.URL{
		Scheme: "file",
		Path:   slash,
	}
	return u.String()
}

// FormatDialogResponse encodes a DialogResponse into the line-based protocol read by linbeam_filedialog.dll.
func FormatDialogResponse(resp DialogResponse) string {
	status := resp.Status
	if status == "" {
		status = "fallback"
	}
	var b strings.Builder
	b.WriteString("STATUS=")
	b.WriteString(status)
	b.WriteByte('\n')
	if resp.FilterIndex >= 1 {
		b.WriteString(fmt.Sprintf("FILTER_INDEX=%d\n", resp.FilterIndex))
	}
	for _, p := range resp.Paths {
		if p == "" {
			continue
		}
		b.WriteString("PATH=")
		b.WriteString(percentEncodeRFC3986(p))
		b.WriteByte('\n')
	}
	return b.String()
}

// percentEncodeRFC3986 strictly escapes all bytes except unreserved [A-Za-z0-9-_.~]
// so spaces remain %20 (never '+') and C decoders can round-trip arbitrary UTF-8 cleanly.
func percentEncodeRFC3986(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return b.String()
}
