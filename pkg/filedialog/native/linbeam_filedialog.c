#ifndef COBJMACROS
#define COBJMACROS
#endif
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#ifndef _CRT_SECURE_NO_WARNINGS
#define _CRT_SECURE_NO_WARNINGS
#endif
#ifndef _WIN32_WINNT
#define _WIN32_WINNT 0x0601
#endif

#include <winsock2.h>
#include <ws2tcpip.h>
#include <windows.h>
#include <objbase.h>
#include <shobjidl.h>
#include <stdio.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <wchar.h>

/* Explicit GUID constants so no extra UUID libraries are required under MSVC or MinGW. */
static const GUID LFD_CLSID_FileOpenDialog = {0xDC1C5A9C, 0xE88A, 0x4DDE, {0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}};
static const GUID LFD_CLSID_FileSaveDialog = {0xC0B4E2F3, 0xBA21, 0x4773, {0x8D, 0xBA, 0x33, 0x5E, 0xC9, 0x46, 0xEB, 0x8B}};

static const GUID LFD_IID_IUnknown        = {0x00000000, 0x0000, 0x0000, {0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const GUID LFD_IID_IClassFactory   = {0x00000001, 0x0000, 0x0000, {0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}};
static const GUID LFD_IID_IModalWindow    = {0xB4DB1657, 0x70D7, 0x485E, {0x8E, 0x3E, 0x6F, 0xCB, 0x5A, 0x5C, 0x18, 0x02}};
static const GUID LFD_IID_IFileDialog     = {0x42F85136, 0xDB7E, 0x439C, {0x85, 0xF1, 0xE4, 0x07, 0x5D, 0x13, 0x5F, 0xC8}};
static const GUID LFD_IID_IFileOpenDialog = {0xD57C7288, 0xD4AD, 0x4768, {0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}};
static const GUID LFD_IID_IFileSaveDialog = {0x84BCCD23, 0x5FDE, 0x4CDB, {0xAE, 0xA4, 0xAF, 0x64, 0xB8, 0x3D, 0x78, 0xAB}};
static const GUID LFD_IID_IShellItem      = {0x43826D1E, 0xE718, 0x42EE, {0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}};
static const GUID LFD_IID_IShellItemArray = {0xB63EA76D, 0x1F85, 0x456F, {0xA1, 0x9C, 0x48, 0x15, 0x9E, 0xFA, 0x85, 0x8B}};

#ifndef ERROR_CANCELLED
#define ERROR_CANCELLED 1223L
#endif

#define LFD_MAX_EVENTS 8

static volatile LONG g_moduleRefCount = 0;

static int guid_eq(const GUID *a, const GUID *b) {
    return a && b && memcmp(a, b, sizeof(GUID)) == 0;
}

static void lfd_log(const char *fmt, ...) {
    WCHAR logPath[MAX_PATH];
    DWORD n;
    HANDLE hFile;
    char msg[896];
    char line[1024];
    va_list ap;
    int hdrLen;
    int msgLen;
    int totalLen;
    DWORD written = 0;

    n = GetEnvironmentVariableW(L"LINBEAM_DIALOG_LOG", logPath, MAX_PATH);
    if (n == 0 || n >= MAX_PATH) {
        WCHAR winDir[MAX_PATH];
        DWORD wn = GetWindowsDirectoryW(winDir, MAX_PATH - 32);
        if (wn == 0 || wn >= MAX_PATH - 32) {
            return;
        }
        wcscpy(logPath, winDir);
        wcscat(logPath, L"\\linbeam_dialog.log");
        if (GetFileAttributesW(logPath) == INVALID_FILE_ATTRIBUTES) {
            return;
        }
    }

    msg[0] = '\0';
    va_start(ap, fmt);
    msgLen = _vsnprintf(msg, sizeof(msg) - 1, fmt, ap);
    va_end(ap);
    msg[sizeof(msg) - 1] = '\0';
    if (msgLen < 0) {
        msgLen = (int)strlen(msg);
    } else if ((size_t)msgLen >= sizeof(msg)) {
        msgLen = (int)(sizeof(msg) - 1);
    }

    hdrLen = sprintf(line, "[tid=%lu] ", (unsigned long)GetCurrentThreadId());
    if (hdrLen < 0) {
        hdrLen = 0;
    }
    if ((size_t)(hdrLen + msgLen + 2) > sizeof(line)) {
        msgLen = (int)sizeof(line) - hdrLen - 2;
        if (msgLen < 0) {
            msgLen = 0;
        }
    }
    if (msgLen > 0) {
        memcpy(line + hdrLen, msg, (size_t)msgLen);
    }
    line[hdrLen + msgLen] = '\n';
    totalLen = hdrLen + msgLen + 1;

    hFile = CreateFileW(
        logPath, FILE_APPEND_DATA, FILE_SHARE_READ | FILE_SHARE_WRITE,
        NULL, OPEN_ALWAYS, FILE_ATTRIBUTE_NORMAL, NULL
    );
    if (hFile != INVALID_HANDLE_VALUE) {
        WriteFile(hFile, line, (DWORD)totalLen, &written, NULL);
        CloseHandle(hFile);
    }
}

static WCHAR *dup_wstr_heap(const WCHAR *s) {
    size_t len;
    WCHAR *out;
    if (!s) {
        return NULL;
    }
    len = wcslen(s);
    out = (WCHAR *)HeapAlloc(GetProcessHeap(), 0, (len + 1) * sizeof(WCHAR));
    if (out) {
        memcpy(out, s, (len + 1) * sizeof(WCHAR));
    }
    return out;
}

static void free_wstr_heap(WCHAR **p) {
    if (p && *p) {
        HeapFree(GetProcessHeap(), 0, *p);
        *p = NULL;
    }
}

static WCHAR *dup_wstr_cotask(const WCHAR *s) {
    size_t len;
    WCHAR *out;
    if (!s) {
        s = L"";
    }
    len = wcslen(s);
    out = (WCHAR *)CoTaskMemAlloc((len + 1) * sizeof(WCHAR));
    if (out) {
        memcpy(out, s, (len + 1) * sizeof(WCHAR));
    }
    return out;
}

static const WCHAR *find_last_sep(const WCHAR *s) {
    const WCHAR *last = NULL;
    if (!s) {
        return NULL;
    }
    while (*s) {
        if (*s == L'\\' || *s == L'/') {
            last = s;
        }
        s++;
    }
    return last;
}

static WCHAR *parent_dir_heap(const WCHAR *path) {
    const WCHAR *sep;
    size_t n;
    WCHAR *out;
    if (!path || !*path) {
        return NULL;
    }
    sep = find_last_sep(path);
    if (!sep) {
        return NULL;
    }
    n = (size_t)(sep - path);
    if (n == 2 && path[1] == L':') {
        n = 3;
    } else if (n == 0) {
        n = 1;
    }
    out = (WCHAR *)HeapAlloc(GetProcessHeap(), 0, (n + 1) * sizeof(WCHAR));
    if (out) {
        memcpy(out, path, n * sizeof(WCHAR));
        out[n] = L'\0';
    }
    return out;
}

static int ci_wcs_cmp(const WCHAR *a, const WCHAR *b) {
    if (!a && !b) {
        return 0;
    }
    if (!a) {
        return -1;
    }
    if (!b) {
        return 1;
    }
    return _wcsicmp(a, b);
}

/* -------------------------------------------------------------------------- */
/* Dynamic UTF-8 byte buffer + JSON escaping                                  */
/* -------------------------------------------------------------------------- */

typedef struct {
    char *data;
    size_t len;
    size_t cap;
    int oom;
} ByteBuf;

static int buf_reserve(ByteBuf *b, size_t extra) {
    size_t needed;
    size_t newCap;
    char *nd;
    if (b->oom) {
        return 0;
    }
    if (extra > (size_t)(64 * 1024 * 1024)) {
        b->oom = 1;
        return 0;
    }
    needed = b->len + extra + 1;
    if (needed <= b->cap) {
        return 1;
    }
    newCap = b->cap ? b->cap : 1024;
    while (newCap < needed) {
        newCap *= 2;
    }
    if (b->data) {
        nd = (char *)HeapReAlloc(GetProcessHeap(), 0, b->data, newCap);
    } else {
        nd = (char *)HeapAlloc(GetProcessHeap(), 0, newCap);
    }
    if (!nd) {
        b->oom = 1;
        return 0;
    }
    b->data = nd;
    b->cap = newCap;
    return 1;
}

static void buf_append_n(ByteBuf *b, const char *s, size_t n) {
    if (n == 0) {
        return;
    }
    if (!buf_reserve(b, n)) {
        return;
    }
    memcpy(b->data + b->len, s, n);
    b->len += n;
    b->data[b->len] = '\0';
}

static void buf_append_str(ByteBuf *b, const char *s) {
    if (s) {
        buf_append_n(b, s, strlen(s));
    }
}

static void buf_append_char(ByteBuf *b, char c) {
    buf_append_n(b, &c, 1);
}

static void buf_free(ByteBuf *b) {
    if (b->data) {
        HeapFree(GetProcessHeap(), 0, b->data);
        b->data = NULL;
    }
    b->len = 0;
    b->cap = 0;
    b->oom = 0;
}

static char *wstr_to_utf8_heap(const WCHAR *ws) {
    int bytes;
    char *out;
    if (!ws || !*ws) {
        out = (char *)HeapAlloc(GetProcessHeap(), 0, 1);
        if (out) {
            out[0] = '\0';
        }
        return out;
    }
    bytes = WideCharToMultiByte(CP_UTF8, 0, ws, -1, NULL, 0, NULL, NULL);
    if (bytes <= 0) {
        return NULL;
    }
    out = (char *)HeapAlloc(GetProcessHeap(), 0, (size_t)bytes);
    if (!out) {
        return NULL;
    }
    if (WideCharToMultiByte(CP_UTF8, 0, ws, -1, out, bytes, NULL, NULL) <= 0) {
        HeapFree(GetProcessHeap(), 0, out);
        return NULL;
    }
    return out;
}

static void buf_append_json_wstr(ByteBuf *b, const WCHAR *ws) {
    char *u8 = wstr_to_utf8_heap(ws);
    const unsigned char *p;
    static const char hex[] = "0123456789abcdef";

    buf_append_char(b, '"');
    if (u8) {
        p = (const unsigned char *)u8;
        while (*p) {
            unsigned char c = *p++;
            switch (c) {
                case '\\': buf_append_n(b, "\\\\", 2); break;
                case '"':  buf_append_n(b, "\\\"", 2); break;
                case '\b': buf_append_n(b, "\\b", 2); break;
                case '\f': buf_append_n(b, "\\f", 2); break;
                case '\n': buf_append_n(b, "\\n", 2); break;
                case '\r': buf_append_n(b, "\\r", 2); break;
                case '\t': buf_append_n(b, "\\t", 2); break;
                default:
                    if (c < 0x20) {
                        char esc[6] = {'\\', 'u', '0', '0', hex[(c >> 4) & 0xF], hex[c & 0xF]};
                        buf_append_n(b, esc, 6);
                    } else {
                        buf_append_char(b, (char)c);
                    }
                    break;
            }
        }
        HeapFree(GetProcessHeap(), 0, u8);
    }
    buf_append_char(b, '"');
}

/* -------------------------------------------------------------------------- */
/* LinuxShellItem (IShellItem)                                                */
/* -------------------------------------------------------------------------- */

typedef struct {
    IShellItem iface;
    LONG refCount;
    WCHAR *path;
} LinuxShellItem;

static IShellItem *LinuxShellItem_Create(const WCHAR *path);

static HRESULT STDMETHODCALLTYPE LSI_QueryInterface(IShellItem *This, REFIID riid, void **ppv) {
    if (!ppv) {
        return E_POINTER;
    }
    *ppv = NULL;
    if (guid_eq(riid, &LFD_IID_IUnknown) || guid_eq(riid, &LFD_IID_IShellItem)) {
        *ppv = This;
        This->lpVtbl->AddRef(This);
        return S_OK;
    }
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE LSI_AddRef(IShellItem *This) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    return (ULONG)InterlockedIncrement(&self->refCount);
}

static ULONG STDMETHODCALLTYPE LSI_Release(IShellItem *This) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    LONG rc = InterlockedDecrement(&self->refCount);
    if (rc == 0) {
        free_wstr_heap(&self->path);
        HeapFree(GetProcessHeap(), 0, self);
        InterlockedDecrement(&g_moduleRefCount);
    }
    return (ULONG)rc;
}

static HRESULT STDMETHODCALLTYPE LSI_BindToHandler(
    IShellItem *This, IBindCtx *pbc, REFGUID bhid, REFIID riid, void **ppv
) {
    (void)This;
    (void)pbc;
    (void)bhid;
    (void)riid;
    if (ppv) {
        *ppv = NULL;
    }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE LSI_GetParent(IShellItem *This, IShellItem **ppsi) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    WCHAR *parent;
    if (!ppsi) {
        return E_POINTER;
    }
    *ppsi = NULL;
    parent = parent_dir_heap(self->path);
    if (!parent) {
        return E_FAIL;
    }
    *ppsi = LinuxShellItem_Create(parent);
    free_wstr_heap(&parent);
    return *ppsi ? S_OK : E_OUTOFMEMORY;
}

static HRESULT STDMETHODCALLTYPE LSI_GetDisplayName(IShellItem *This, SIGDN sigdnName, LPWSTR *ppszName) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    const WCHAR *p;

    if (!ppszName) {
        return E_POINTER;
    }
    *ppszName = NULL;
    p = self->path ? self->path : L"";

    /* SIGDN_NORMALDISPLAY == 0x00000000 */
    if ((DWORD)sigdnName == 0x00000000) {
        const WCHAR *sep = find_last_sep(p);
        const WCHAR *base = (sep && *(sep + 1)) ? (sep + 1) : p;
        *ppszName = dup_wstr_cotask(base);
        return *ppszName ? S_OK : E_OUTOFMEMORY;
    }

    /* SIGDN_URL == 0x80068000 */
    if ((DWORD)sigdnName == 0x80068000) {
        size_t len = wcslen(p);
        WCHAR *url = (WCHAR *)CoTaskMemAlloc((len + 9) * sizeof(WCHAR));
        size_t i;
        if (!url) {
            return E_OUTOFMEMORY;
        }
        memcpy(url, L"file:///", 8 * sizeof(WCHAR));
        for (i = 0; i < len; i++) {
            url[8 + i] = (p[i] == L'\\') ? L'/' : p[i];
        }
        url[8 + len] = L'\0';
        *ppszName = url;
        return S_OK;
    }

    *ppszName = dup_wstr_cotask(p);
    return *ppszName ? S_OK : E_OUTOFMEMORY;
}

static HRESULT STDMETHODCALLTYPE LSI_GetAttributes(IShellItem *This, SFGAOF sfgaoMask, SFGAOF *psfgaoAttribs) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    DWORD attrs;
    SFGAOF res = 0x40000000UL; /* SFGAO_FILESYSTEM */

    if (!psfgaoAttribs) {
        return E_POINTER;
    }
    attrs = (self->path && *self->path) ? GetFileAttributesW(self->path) : INVALID_FILE_ATTRIBUTES;
    if (attrs != INVALID_FILE_ATTRIBUTES && (attrs & FILE_ATTRIBUTE_DIRECTORY)) {
        res |= 0x20000000UL; /* SFGAO_FOLDER */
    }
    *psfgaoAttribs = res & sfgaoMask;
    return ((*psfgaoAttribs == sfgaoMask) ? S_OK : S_FALSE);
}

static HRESULT STDMETHODCALLTYPE LSI_Compare(IShellItem *This, IShellItem *psi, SICHINTF hint, int *piOrder) {
    LinuxShellItem *self = (LinuxShellItem *)This;
    LPWSTR other = NULL;
    HRESULT hr;
    int ord;
    (void)hint;

    if (!piOrder || !psi) {
        return E_INVALIDARG;
    }
    hr = psi->lpVtbl->GetDisplayName(psi, (SIGDN)0x80058000, &other);
    if (FAILED(hr)) {
        hr = psi->lpVtbl->GetDisplayName(psi, (SIGDN)0x80028000, &other);
    }
    if (FAILED(hr)) {
        return hr;
    }
    ord = ci_wcs_cmp(self->path, other);
    CoTaskMemFree(other);
    *piOrder = ord;
    return (ord == 0) ? S_OK : S_FALSE;
}

static IShellItemVtbl g_shellItemVtbl = {
    LSI_QueryInterface,
    LSI_AddRef,
    LSI_Release,
    LSI_BindToHandler,
    LSI_GetParent,
    LSI_GetDisplayName,
    LSI_GetAttributes,
    LSI_Compare
};

static IShellItem *LinuxShellItem_Create(const WCHAR *path) {
    LinuxShellItem *item = (LinuxShellItem *)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(LinuxShellItem));
    if (!item) {
        return NULL;
    }
    item->iface.lpVtbl = &g_shellItemVtbl;
    item->refCount = 1;
    item->path = dup_wstr_heap(path ? path : L"");
    if (!item->path) {
        HeapFree(GetProcessHeap(), 0, item);
        return NULL;
    }
    InterlockedIncrement(&g_moduleRefCount);
    return &item->iface;
}

/* -------------------------------------------------------------------------- */
/* LinuxShellItemArray (IShellItemArray)                                      */
/* -------------------------------------------------------------------------- */

typedef struct {
    IShellItemArray iface;
    LONG refCount;
    WCHAR **paths;
    DWORD count;
} LinuxShellItemArray;

static IShellItemArray *LinuxShellItemArray_Create(WCHAR **paths, UINT count);

static HRESULT STDMETHODCALLTYPE LSIA_QueryInterface(IShellItemArray *This, REFIID riid, void **ppv) {
    if (!ppv) {
        return E_POINTER;
    }
    *ppv = NULL;
    if (guid_eq(riid, &LFD_IID_IUnknown) || guid_eq(riid, &LFD_IID_IShellItemArray)) {
        *ppv = This;
        This->lpVtbl->AddRef(This);
        return S_OK;
    }
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE LSIA_AddRef(IShellItemArray *This) {
    LinuxShellItemArray *self = (LinuxShellItemArray *)This;
    return (ULONG)InterlockedIncrement(&self->refCount);
}

static ULONG STDMETHODCALLTYPE LSIA_Release(IShellItemArray *This) {
    LinuxShellItemArray *self = (LinuxShellItemArray *)This;
    LONG rc = InterlockedDecrement(&self->refCount);
    if (rc == 0) {
        DWORD i;
        if (self->paths) {
            for (i = 0; i < self->count; i++) {
                free_wstr_heap(&self->paths[i]);
            }
            HeapFree(GetProcessHeap(), 0, self->paths);
        }
        HeapFree(GetProcessHeap(), 0, self);
        InterlockedDecrement(&g_moduleRefCount);
    }
    return (ULONG)rc;
}

static HRESULT STDMETHODCALLTYPE LSIA_BindToHandler(
    IShellItemArray *This, IBindCtx *pbc, REFGUID bhid, REFIID riid, void **ppvOut
) {
    (void)This; (void)pbc; (void)bhid; (void)riid;
    if (ppvOut) { *ppvOut = NULL; }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE LSIA_GetPropertyStore(
    IShellItemArray *This, GETPROPERTYSTOREFLAGS flags, REFIID riid, void **ppv
) {
    (void)This; (void)flags; (void)riid;
    if (ppv) { *ppv = NULL; }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE LSIA_GetPropertyDescriptionList(
    IShellItemArray *This, REFPROPERTYKEY keyType, REFIID riid, void **ppv
) {
    (void)This; (void)keyType; (void)riid;
    if (ppv) { *ppv = NULL; }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE LSIA_GetAttributes(
    IShellItemArray *This, SIATTRIBFLAGS AttribFlags, SFGAOF sfgaoMask, SFGAOF *psfgaoAttribs
) {
    (void)This; (void)AttribFlags; (void)sfgaoMask;
    if (psfgaoAttribs) { *psfgaoAttribs = 0; }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE LSIA_GetCount(IShellItemArray *This, DWORD *pdwNumItems) {
    LinuxShellItemArray *self = (LinuxShellItemArray *)This;
    if (!pdwNumItems) {
        return E_POINTER;
    }
    *pdwNumItems = self->count;
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE LSIA_GetItemAt(IShellItemArray *This, DWORD dwIndex, IShellItem **ppsi) {
    LinuxShellItemArray *self = (LinuxShellItemArray *)This;
    if (!ppsi) {
        return E_POINTER;
    }
    *ppsi = NULL;
    if (dwIndex >= self->count) {
        return E_INVALIDARG;
    }
    *ppsi = LinuxShellItem_Create(self->paths[dwIndex]);
    return *ppsi ? S_OK : E_OUTOFMEMORY;
}

static HRESULT STDMETHODCALLTYPE LSIA_EnumItems(IShellItemArray *This, IEnumShellItems **ppenumShellItems) {
    (void)This;
    if (ppenumShellItems) { *ppenumShellItems = NULL; }
    return E_NOTIMPL;
}

static IShellItemArrayVtbl g_shellItemArrayVtbl = {
    LSIA_QueryInterface,
    LSIA_AddRef,
    LSIA_Release,
    LSIA_BindToHandler,
    LSIA_GetPropertyStore,
    LSIA_GetPropertyDescriptionList,
    LSIA_GetAttributes,
    LSIA_GetCount,
    LSIA_GetItemAt,
    LSIA_EnumItems
};

static IShellItemArray *LinuxShellItemArray_Create(WCHAR **paths, UINT count) {
    LinuxShellItemArray *arr = (LinuxShellItemArray *)HeapAlloc(
        GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(LinuxShellItemArray)
    );
    UINT i;
    if (!arr) {
        return NULL;
    }
    arr->iface.lpVtbl = &g_shellItemArrayVtbl;
    arr->refCount = 1;
    arr->count = (DWORD)count;
    if (count > 0) {
        arr->paths = (WCHAR **)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, count * sizeof(WCHAR *));
        if (!arr->paths) {
            HeapFree(GetProcessHeap(), 0, arr);
            return NULL;
        }
        for (i = 0; i < count; i++) {
            arr->paths[i] = dup_wstr_heap(paths[i]);
            if (!arr->paths[i]) {
                DWORD j;
                for (j = 0; j < i; j++) {
                    free_wstr_heap(&arr->paths[j]);
                }
                HeapFree(GetProcessHeap(), 0, arr->paths);
                HeapFree(GetProcessHeap(), 0, arr);
                return NULL;
            }
        }
    }
    InterlockedIncrement(&g_moduleRefCount);
    return &arr->iface;
}

/* -------------------------------------------------------------------------- */
/* LinuxFileDialog (IFileOpenDialog / IFileSaveDialog)                        */
/* -------------------------------------------------------------------------- */

typedef struct {
    WCHAR *name;
    WCHAR *spec;
} OwnedFilterSpec;

typedef struct {
    void *lpVtbl;
    LONG refCount;
    BOOL isSave;
    FILEOPENDIALOGOPTIONS options;
    WCHAR *title;
    WCHAR *fileName;
    WCHAR *defaultExt;
    WCHAR *folder;
    WCHAR *defaultFolder;
    WCHAR *okLabel;
    OwnedFilterSpec *filters;
    UINT filterCount;
    UINT filterIndex;
    IFileDialogEvents *events[LFD_MAX_EVENTS];
    DWORD cookies[LFD_MAX_EVENTS];
    DWORD nextCookie;
    WCHAR **results;
    UINT resultCount;
} LinuxFileDialog;

static void lfd_clear_filters(LinuxFileDialog *self) {
    UINT i;
    if (self->filters) {
        for (i = 0; i < self->filterCount; i++) {
            free_wstr_heap(&self->filters[i].name);
            free_wstr_heap(&self->filters[i].spec);
        }
        HeapFree(GetProcessHeap(), 0, self->filters);
        self->filters = NULL;
    }
    self->filterCount = 0;
}

static void lfd_clear_results(LinuxFileDialog *self) {
    UINT i;
    if (self->results) {
        for (i = 0; i < self->resultCount; i++) {
            free_wstr_heap(&self->results[i]);
        }
        HeapFree(GetProcessHeap(), 0, self->results);
        self->results = NULL;
    }
    self->resultCount = 0;
}

static void lfd_clear_events(LinuxFileDialog *self) {
    int i;
    for (i = 0; i < LFD_MAX_EVENTS; i++) {
        if (self->events[i]) {
            self->events[i]->lpVtbl->Release(self->events[i]);
            self->events[i] = NULL;
            self->cookies[i] = 0;
        }
    }
}

static void lfd_destroy(LinuxFileDialog *self) {
    free_wstr_heap(&self->title);
    free_wstr_heap(&self->fileName);
    free_wstr_heap(&self->defaultExt);
    free_wstr_heap(&self->folder);
    free_wstr_heap(&self->defaultFolder);
    free_wstr_heap(&self->okLabel);
    lfd_clear_filters(self);
    lfd_clear_results(self);
    lfd_clear_events(self);
    HeapFree(GetProcessHeap(), 0, self);
    InterlockedDecrement(&g_moduleRefCount);
}

static HRESULT lfd_shellitem_path(IShellItem *psi, WCHAR **outHeap) {
    LPWSTR p = NULL;
    HRESULT hr;
    *outHeap = NULL;
    if (!psi) {
        return E_INVALIDARG;
    }
    hr = psi->lpVtbl->GetDisplayName(psi, (SIGDN)0x80058000, &p); /* SIGDN_FILESYSPATH */
    if (FAILED(hr) || !p || !*p) {
        if (p) { CoTaskMemFree(p); p = NULL; }
        hr = psi->lpVtbl->GetDisplayName(psi, (SIGDN)0x80028000, &p); /* SIGDN_DESKTOPABSOLUTEPARSING */
    }
    if (SUCCEEDED(hr) && p) {
        *outHeap = dup_wstr_heap(p);
        CoTaskMemFree(p);
        return *outHeap ? S_OK : E_OUTOFMEMORY;
    }
    if (p) { CoTaskMemFree(p); }
    return FAILED(hr) ? hr : E_FAIL;
}

/* -------------------------------------------------------------------------- */
/* Bridge configuration & HTTP communication                                  */
/* -------------------------------------------------------------------------- */

static int read_bridge_config(int *outPort, char *outToken, size_t tokenCap) {
    WCHAR wPort[32];
    WCHAR wTok[256];
    WCHAR winDir[MAX_PATH];
    WCHAR cfgPath[MAX_PATH];
    WCHAR disableEnv[16];
    DWORD n;
    HANDLE hFile;
    char buf[512];
    DWORD readBytes = 0;
    char *line1;
    char *line2;
    char *p;
    int portVal;

    *outPort = 0;
    if (tokenCap > 0) {
        outToken[0] = '\0';
    }

    n = GetEnvironmentVariableW(L"LINBEAM_NATIVE_DIALOG", disableEnv, 16);
    if (n > 0 && wcscmp(disableEnv, L"0") == 0) {
        lfd_log("read_bridge_config disabled via LINBEAM_NATIVE_DIALOG=0");
        return 0;
    }

    if (GetEnvironmentVariableW(L"LINBEAM_DIALOG_PORT", wPort, 32) > 0 &&
        GetEnvironmentVariableW(L"LINBEAM_DIALOG_TOKEN", wTok, 256) > 0) {
        portVal = _wtoi(wPort);
        if (portVal > 0 && portVal <= 65535) {
            int conv = WideCharToMultiByte(CP_UTF8, 0, wTok, -1, outToken, (int)tokenCap, NULL, NULL);
            if (conv > 1) {
                *outPort = portVal;
                lfd_log("read_bridge_config loaded from env port=%d", portVal);
                return 1;
            }
        }
    }

    n = GetWindowsDirectoryW(winDir, MAX_PATH);
    if (n == 0 || n >= MAX_PATH - 32) {
        lfd_log("read_bridge_config GetWindowsDirectoryW failed");
        return 0;
    }
    wcscpy(cfgPath, winDir);
    wcscat(cfgPath, L"\\linbeam_dialog.cfg");
    hFile = CreateFileW(cfgPath, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (hFile == INVALID_HANDLE_VALUE) {
        lfd_log("read_bridge_config CreateFileW failed err=%lu", (unsigned long)GetLastError());
        return 0;
    }
    if (!ReadFile(hFile, buf, sizeof(buf) - 1, &readBytes, NULL) || readBytes == 0) {
        lfd_log("read_bridge_config ReadFile failed err=%lu", (unsigned long)GetLastError());
        CloseHandle(hFile);
        return 0;
    }
    CloseHandle(hFile);
    buf[readBytes] = '\0';

    line1 = buf;
    while (*line1 == '\r' || *line1 == '\n' || *line1 == ' ' || *line1 == '\t') {
        line1++;
    }
    p = line1;
    while (*p && *p != '\r' && *p != '\n') {
        p++;
    }
    if (*p) {
        *p++ = '\0';
    }
    portVal = atoi(line1);
    if (portVal <= 0 || portVal > 65535) {
        lfd_log("read_bridge_config invalid port in cfg");
        return 0;
    }

    while (*p == '\r' || *p == '\n') {
        p++;
    }
    line2 = p;
    while (*p && *p != '\r' && *p != '\n') {
        p++;
    }
    *p = '\0';
    if (!*line2 || strlen(line2) >= tokenCap) {
        lfd_log("read_bridge_config invalid token in cfg");
        return 0;
    }
    strcpy(outToken, line2);
    *outPort = portVal;
    lfd_log("read_bridge_config loaded from cfg port=%d", portVal);
    return 1;
}

static int build_dialog_json(const LinuxFileDialog *self, ByteBuf *out) {
    const char *mode = "open";
    const WCHAR *initDir;
    UINT i;
    char numBuf[64];

    if (self->options & 0x00000020UL) { /* FOS_PICKFOLDERS */
        mode = "folder";
    } else if (self->isSave) {
        mode = "save";
    }

    initDir = (self->folder && *self->folder) ? self->folder : self->defaultFolder;

    buf_append_str(out, "{\"mode\":\"");
    buf_append_str(out, mode);
    buf_append_str(out, "\",\"multiple\":");
    buf_append_str(out, (!self->isSave && (self->options & 0x00000200UL)) ? "true" : "false"); /* FOS_ALLOWMULTISELECT */
    buf_append_str(out, ",\"overwrite_prompt\":");
    buf_append_str(out, (self->options & 0x00000002UL) ? "true" : "false"); /* FOS_OVERWRITEPROMPT */
    buf_append_str(out, ",\"title\":");
    buf_append_json_wstr(out, self->title);
    buf_append_str(out, ",\"initial_dir\":");
    buf_append_json_wstr(out, initDir);
    buf_append_str(out, ",\"default_name\":");
    buf_append_json_wstr(out, self->fileName);
    buf_append_str(out, ",\"default_ext\":");
    buf_append_json_wstr(out, self->defaultExt);
    buf_append_str(out, ",\"ok_label\":");
    buf_append_json_wstr(out, self->okLabel);

    sprintf(numBuf, ",\"filter_index\":%u,\"filters\":[", self->filterIndex);
    buf_append_str(out, numBuf);

    for (i = 0; i < self->filterCount; i++) {
        if (i > 0) {
            buf_append_char(out, ',');
        }
        buf_append_str(out, "{\"name\":");
        buf_append_json_wstr(out, self->filters[i].name);
        buf_append_str(out, ",\"spec\":");
        buf_append_json_wstr(out, self->filters[i].spec);
        buf_append_char(out, '}');
    }

    buf_append_str(out, "]}");
    return !out->oom;
}

static int hex_val(char c) {
    if (c >= '0' && c <= '9') return c - '0';
    if (c >= 'a' && c <= 'f') return c - 'a' + 10;
    if (c >= 'A' && c <= 'F') return c - 'A' + 10;
    return -1;
}

static WCHAR *percent_decode_utf8_to_wstr(const char *src) {
    size_t slen = strlen(src);
    char *raw = (char *)HeapAlloc(GetProcessHeap(), 0, slen + 1);
    size_t di = 0;
    size_t si = 0;
    int wlen;
    WCHAR *wout;

    if (!raw) {
        return NULL;
    }
    while (si < slen) {
        if (src[si] == '%' && si + 2 < slen) {
            int hi = hex_val(src[si + 1]);
            int lo = hex_val(src[si + 2]);
            if (hi >= 0 && lo >= 0) {
                raw[di++] = (char)((hi << 4) | lo);
                si += 3;
                continue;
            }
        }
        raw[di++] = src[si++];
    }
    raw[di] = '\0';

    if (di == 0) {
        HeapFree(GetProcessHeap(), 0, raw);
        return dup_wstr_heap(L"");
    }

    wlen = MultiByteToWideChar(CP_UTF8, 0, raw, (int)di, NULL, 0);
    if (wlen <= 0) {
        HeapFree(GetProcessHeap(), 0, raw);
        return NULL;
    }
    wout = (WCHAR *)HeapAlloc(GetProcessHeap(), 0, ((size_t)wlen + 1) * sizeof(WCHAR));
    if (wout) {
        if (MultiByteToWideChar(CP_UTF8, 0, raw, (int)di, wout, wlen) > 0) {
            wout[wlen] = L'\0';
        } else {
            HeapFree(GetProcessHeap(), 0, wout);
            wout = NULL;
        }
    }
    HeapFree(GetProcessHeap(), 0, raw);
    return wout;
}

typedef enum {
    BRIDGE_OK = 0,
    BRIDGE_CANCEL = 1,
    BRIDGE_FALLBACK = 2
} BridgeOutcome;

typedef struct {
    int port;
    char token[256];
    const char *jsonBody;
    size_t jsonLen;
    BridgeOutcome outcome;
    UINT filterIndex;
    WCHAR **paths;
    UINT pathCount;
} BridgeCallCtx;

static int parse_bridge_http_response(const char *resp, size_t respLen, BridgeCallCtx *ctx) {
    const char *hdrEnd;
    const char *statusEnd;
    int httpCode = 0;
    const char *body;
    const char *p;
    size_t bodyLen;
    char *bodyCopy;
    UINT pathCap = 0;

    if (!resp || respLen < 12 || memcmp(resp, "HTTP/1.", 7) != 0) {
        return 0;
    }
    statusEnd = strstr(resp, "\r\n");
    if (!statusEnd) {
        return 0;
    }
    {
        const char *sp = strchr(resp, ' ');
        if (sp && sp < statusEnd) {
            httpCode = atoi(sp + 1);
        }
    }
    if (httpCode != 200) {
        return 0;
    }

    hdrEnd = strstr(resp, "\r\n\r\n");
    if (!hdrEnd) {
        return 0;
    }
    body = hdrEnd + 4;
    bodyLen = respLen - (size_t)(body - resp);
    bodyCopy = (char *)HeapAlloc(GetProcessHeap(), 0, bodyLen + 1);
    if (!bodyCopy) {
        return 0;
    }
    memcpy(bodyCopy, body, bodyLen);
    bodyCopy[bodyLen] = '\0';

    ctx->outcome = BRIDGE_FALLBACK;
    p = bodyCopy;
    while (*p) {
        char *line = (char *)p;
        char *eol = strchr(line, '\n');
        size_t llen;
        if (eol) {
            *eol = '\0';
            p = eol + 1;
        } else {
            p += strlen(line);
        }
        llen = strlen(line);
        if (llen > 0 && line[llen - 1] == '\r') {
            line[llen - 1] = '\0';
        }
        if (strcmp(line, "STATUS=ok") == 0) {
            ctx->outcome = BRIDGE_OK;
        } else if (strcmp(line, "STATUS=cancel") == 0) {
            ctx->outcome = BRIDGE_CANCEL;
        } else if (strcmp(line, "STATUS=fallback") == 0) {
            ctx->outcome = BRIDGE_FALLBACK;
        } else if (strncmp(line, "FILTER_INDEX=", 13) == 0) {
            int idx = atoi(line + 13);
            if (idx >= 1) {
                ctx->filterIndex = (UINT)idx;
            }
        } else if (strncmp(line, "PATH=", 5) == 0) {
            WCHAR *wp = percent_decode_utf8_to_wstr(line + 5);
            if (wp && *wp) {
                if (ctx->pathCount >= pathCap) {
                    UINT newCap = pathCap ? pathCap * 2 : 8;
                    WCHAR **np = ctx->paths
                        ? (WCHAR **)HeapReAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, ctx->paths, newCap * sizeof(WCHAR *))
                        : (WCHAR **)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, newCap * sizeof(WCHAR *));
                    if (np) {
                        ctx->paths = np;
                        pathCap = newCap;
                    } else {
                        free_wstr_heap(&wp);
                    }
                }
                if (ctx->pathCount < pathCap) {
                    ctx->paths[ctx->pathCount++] = wp;
                }
            } else {
                free_wstr_heap(&wp);
            }
        }
    }

    HeapFree(GetProcessHeap(), 0, bodyCopy);
    return 1;
}

static DWORD WINAPI bridge_http_worker(LPVOID param) {
    BridgeCallCtx *ctx = (BridgeCallCtx *)param;
    WSADATA wsa;
    SOCKET sock = INVALID_SOCKET;
    struct sockaddr_in addr;
    char hdr[512];
    int hdrLen;
    size_t sentTotal = 0;
    ByteBuf respBuf;
    char recvTmp[4096];

    ctx->outcome = BRIDGE_FALLBACK;
    memset(&respBuf, 0, sizeof(respBuf));

    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) {
        lfd_log("bridge_http_worker WSAStartup failed");
        return 0;
    }

    sock = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (sock == INVALID_SOCKET) {
        lfd_log("bridge_http_worker socket failed err=%d", WSAGetLastError());
        WSACleanup();
        return 0;
    }

    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((u_short)ctx->port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);

    if (connect(sock, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        lfd_log("bridge_http_worker connect(127.0.0.1:%d) failed err=%d", ctx->port, WSAGetLastError());
        closesocket(sock);
        WSACleanup();
        return 0;
    }

    hdrLen = sprintf(
        hdr,
        "POST /dialog HTTP/1.1\r\n"
        "Host: 127.0.0.1:%d\r\n"
        "X-Linbeam-Token: %s\r\n"
        "Content-Type: application/json; charset=utf-8\r\n"
        "Content-Length: %lu\r\n"
        "Connection: close\r\n\r\n",
        ctx->port,
        ctx->token,
        (unsigned long)ctx->jsonLen
    );

    if (send(sock, hdr, hdrLen, 0) != hdrLen) {
        lfd_log("bridge_http_worker send header failed err=%d", WSAGetLastError());
        closesocket(sock);
        WSACleanup();
        return 0;
    }

    while (sentTotal < ctx->jsonLen) {
        int chunk = send(sock, ctx->jsonBody + sentTotal, (int)(ctx->jsonLen - sentTotal), 0);
        if (chunk <= 0) {
            lfd_log("bridge_http_worker send body failed err=%d", WSAGetLastError());
            closesocket(sock);
            WSACleanup();
            return 0;
        }
        sentTotal += (size_t)chunk;
    }

    for (;;) {
        int n = recv(sock, recvTmp, sizeof(recvTmp), 0);
        if (n <= 0) {
            break;
        }
        if (respBuf.len + (size_t)n > (size_t)(16 * 1024 * 1024)) {
            buf_free(&respBuf);
            closesocket(sock);
            WSACleanup();
            return 0;
        }
        buf_append_n(&respBuf, recvTmp, (size_t)n);
        if (respBuf.oom) {
            buf_free(&respBuf);
            closesocket(sock);
            WSACleanup();
            return 0;
        }
    }

    closesocket(sock);
    WSACleanup();

    if (!respBuf.data || !parse_bridge_http_response(respBuf.data, respBuf.len, ctx)) {
        lfd_log("bridge_http_worker parse_bridge_http_response failed len=%lu", (unsigned long)respBuf.len);
        ctx->outcome = BRIDGE_FALLBACK;
    } else {
        lfd_log("bridge_http_worker outcome=%d paths=%u filterIndex=%u", (int)ctx->outcome, ctx->pathCount, ctx->filterIndex);
    }
    buf_free(&respBuf);
    return 0;
}

/* -------------------------------------------------------------------------- */
/* Fallback to Wine's built-in comdlg32.dll when portal/CLI cannot run        */
/* -------------------------------------------------------------------------- */

typedef HRESULT (WINAPI *PFN_DllGetClassObject)(REFCLSID rclsid, REFIID riid, LPVOID *ppv);
typedef HRESULT (WINAPI *PFN_SHCreateItemFromParsingName)(PCWSTR pszPath, IBindCtx *pbc, REFIID riid, void **ppv);

static IShellItem *create_real_shell_item(const WCHAR *path) {
    HMODULE hShell;
    PFN_SHCreateItemFromParsingName pfn;
    IShellItem *psi = NULL;
    if (!path || !*path) {
        return NULL;
    }
    hShell = GetModuleHandleW(L"shell32.dll");
    if (!hShell) {
        hShell = LoadLibraryW(L"shell32.dll");
    }
    if (hShell) {
        pfn = (PFN_SHCreateItemFromParsingName)GetProcAddress(hShell, "SHCreateItemFromParsingName");
        if (pfn && SUCCEEDED(pfn(path, NULL, &LFD_IID_IShellItem, (void **)&psi))) {
            return psi;
        }
    }
    return LinuxShellItem_Create(path);
}

static HRESULT lfd_fallback_show(LinuxFileDialog *self, HWND hwndOwner) {
    HMODULE hComdlg;
    PFN_DllGetClassObject pfnGetClass;
    IClassFactory *pCF = NULL;
    IFileDialog *pReal = NULL;
    const GUID *clsid = self->isSave ? &LFD_CLSID_FileSaveDialog : &LFD_CLSID_FileOpenDialog;
    DWORD realCookies[LFD_MAX_EVENTS];
    int i;
    HRESULT hr;

    memset(realCookies, 0, sizeof(realCookies));
    lfd_log("lfd_fallback_show invoked isSave=%d", (int)self->isSave);

    hComdlg = LoadLibraryW(L"comdlg32.dll");
    if (!hComdlg) {
        lfd_log("lfd_fallback_show LoadLibraryW(comdlg32.dll) failed err=%lu", (unsigned long)GetLastError());
        return E_FAIL;
    }
    pfnGetClass = (PFN_DllGetClassObject)GetProcAddress(hComdlg, "DllGetClassObject");
    if (!pfnGetClass) {
        lfd_log("lfd_fallback_show GetProcAddress(DllGetClassObject) failed");
        return E_FAIL;
    }
    hr = pfnGetClass(clsid, &LFD_IID_IClassFactory, (void **)&pCF);
    if (FAILED(hr) || !pCF) {
        lfd_log("lfd_fallback_show pfnGetClass failed hr=0x%08lx", (unsigned long)hr);
        return FAILED(hr) ? hr : E_FAIL;
    }
    hr = pCF->lpVtbl->CreateInstance(pCF, NULL, &LFD_IID_IFileDialog, (void **)&pReal);
    pCF->lpVtbl->Release(pCF);
    if (FAILED(hr) || !pReal) {
        lfd_log("lfd_fallback_show CreateInstance failed hr=0x%08lx", (unsigned long)hr);
        return FAILED(hr) ? hr : E_FAIL;
    }

    pReal->lpVtbl->SetOptions(pReal, self->options);
    if (self->title) {
        pReal->lpVtbl->SetTitle(pReal, self->title);
    }
    if (self->filterCount > 0 && self->filters) {
        COMDLG_FILTERSPEC *specs = (COMDLG_FILTERSPEC *)HeapAlloc(
            GetProcessHeap(), HEAP_ZERO_MEMORY, self->filterCount * sizeof(COMDLG_FILTERSPEC)
        );
        if (specs) {
            UINT fi;
            for (fi = 0; fi < self->filterCount; fi++) {
                specs[fi].pszName = self->filters[fi].name ? self->filters[fi].name : L"";
                specs[fi].pszSpec = self->filters[fi].spec ? self->filters[fi].spec : L"*.*";
            }
            pReal->lpVtbl->SetFileTypes(pReal, self->filterCount, specs);
            HeapFree(GetProcessHeap(), 0, specs);
        }
    }
    if (self->filterIndex >= 1) {
        pReal->lpVtbl->SetFileTypeIndex(pReal, self->filterIndex);
    }
    if (self->defaultExt) {
        pReal->lpVtbl->SetDefaultExtension(pReal, self->defaultExt);
    }
    if (self->fileName) {
        pReal->lpVtbl->SetFileName(pReal, self->fileName);
    }
    if (self->okLabel) {
        pReal->lpVtbl->SetOkButtonLabel(pReal, self->okLabel);
    }
    if (self->defaultFolder && *self->defaultFolder) {
        IShellItem *psiDef = create_real_shell_item(self->defaultFolder);
        if (psiDef) {
            pReal->lpVtbl->SetDefaultFolder(pReal, psiDef);
            psiDef->lpVtbl->Release(psiDef);
        }
    }
    if (self->folder && *self->folder) {
        IShellItem *psiFld = create_real_shell_item(self->folder);
        if (psiFld) {
            pReal->lpVtbl->SetFolder(pReal, psiFld);
            psiFld->lpVtbl->Release(psiFld);
        }
    }

    for (i = 0; i < LFD_MAX_EVENTS; i++) {
        if (self->events[i]) {
            pReal->lpVtbl->Advise(pReal, self->events[i], &realCookies[i]);
        }
    }

    hr = pReal->lpVtbl->Show(pReal, hwndOwner);

    if (SUCCEEDED(hr)) {
        UINT idx = 0;
        if (SUCCEEDED(pReal->lpVtbl->GetFileTypeIndex(pReal, &idx)) && idx >= 1) {
            self->filterIndex = idx;
        }
        lfd_clear_results(self);
        if (!self->isSave) {
            IFileOpenDialog *pRealOpen = NULL;
            if (SUCCEEDED(pReal->lpVtbl->QueryInterface(pReal, &LFD_IID_IFileOpenDialog, (void **)&pRealOpen)) && pRealOpen) {
                IShellItemArray *pArr = NULL;
                if (SUCCEEDED(pRealOpen->lpVtbl->GetResults(pRealOpen, &pArr)) && pArr) {
                    DWORD cnt = 0;
                    if (SUCCEEDED(pArr->lpVtbl->GetCount(pArr, &cnt)) && cnt > 0) {
                        self->results = (WCHAR **)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, cnt * sizeof(WCHAR *));
                        if (self->results) {
                            DWORD ri;
                            for (ri = 0; ri < cnt; ri++) {
                                IShellItem *psiItem = NULL;
                                if (SUCCEEDED(pArr->lpVtbl->GetItemAt(pArr, ri, &psiItem)) && psiItem) {
                                    WCHAR *itemPath = NULL;
                                    if (SUCCEEDED(lfd_shellitem_path(psiItem, &itemPath)) && itemPath) {
                                        self->results[self->resultCount++] = itemPath;
                                    }
                                    psiItem->lpVtbl->Release(psiItem);
                                }
                            }
                        }
                    }
                    pArr->lpVtbl->Release(pArr);
                }
                pRealOpen->lpVtbl->Release(pRealOpen);
            }
        }
        if (self->resultCount == 0) {
            IShellItem *psiRes = NULL;
            if (SUCCEEDED(pReal->lpVtbl->GetResult(pReal, &psiRes)) && psiRes) {
                WCHAR *itemPath = NULL;
                if (SUCCEEDED(lfd_shellitem_path(psiRes, &itemPath)) && itemPath) {
                    self->results = (WCHAR **)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(WCHAR *));
                    if (self->results) {
                        self->results[0] = itemPath;
                        self->resultCount = 1;
                    } else {
                        free_wstr_heap(&itemPath);
                    }
                }
                psiRes->lpVtbl->Release(psiRes);
            }
        }
    }

    for (i = 0; i < LFD_MAX_EVENTS; i++) {
        if (realCookies[i] != 0) {
            pReal->lpVtbl->Unadvise(pReal, realCookies[i]);
        }
    }
    pReal->lpVtbl->Release(pReal);
    lfd_log("lfd_fallback_show done hr=0x%08lx", (unsigned long)hr);
    return hr;
}

/* -------------------------------------------------------------------------- */
/* Shared implementation logic for IFileOpenDialog and IFileSaveDialog        */
/* -------------------------------------------------------------------------- */

static HRESULT lfd_QueryInterface(LinuxFileDialog *self, REFIID riid, void **ppv) {
    if (!ppv) {
        return E_POINTER;
    }
    *ppv = NULL;
    if (guid_eq(riid, &LFD_IID_IUnknown) ||
        guid_eq(riid, &LFD_IID_IModalWindow) ||
        guid_eq(riid, &LFD_IID_IFileDialog) ||
        (!self->isSave && guid_eq(riid, &LFD_IID_IFileOpenDialog)) ||
        (self->isSave && guid_eq(riid, &LFD_IID_IFileSaveDialog))) {
        *ppv = self;
        InterlockedIncrement(&self->refCount);
        return S_OK;
    }
    return E_NOINTERFACE;
}

static ULONG lfd_AddRef(LinuxFileDialog *self) {
    return (ULONG)InterlockedIncrement(&self->refCount);
}

static ULONG lfd_Release(LinuxFileDialog *self) {
    LONG rc = InterlockedDecrement(&self->refCount);
    if (rc == 0) {
        lfd_destroy(self);
    }
    return (ULONG)rc;
}

static HRESULT lfd_Show(LinuxFileDialog *self, HWND hwndOwner) {
    int port = 0;
    char token[256];
    ByteBuf jsonBuf;
    BOOL wasEnabled;
    int attempts = 0;
    HRESULT hr = HRESULT_FROM_WIN32(ERROR_CANCELLED);

    lfd_log("lfd_Show isSave=%d options=0x%08lx filters=%u", (int)self->isSave, (unsigned long)self->options, self->filterCount);

    if (!read_bridge_config(&port, token, sizeof(token))) {
        lfd_log("lfd_Show config unavailable -> fallback");
        return lfd_fallback_show(self, hwndOwner);
    }

    wasEnabled = (hwndOwner && IsWindow(hwndOwner) && IsWindowEnabled(hwndOwner));
    if (wasEnabled) {
        EnableWindow(hwndOwner, FALSE);
    }

    for (attempts = 0; attempts < 16; attempts++) {
        BridgeCallCtx ctx;
        HANDLE hThread;
        BOOL sawQuit = FALSE;
        WPARAM quitParam = 0;

        memset(&jsonBuf, 0, sizeof(jsonBuf));
        if (!build_dialog_json(self, &jsonBuf)) {
            buf_free(&jsonBuf);
            if (wasEnabled) {
                EnableWindow(hwndOwner, TRUE);
                SetForegroundWindow(hwndOwner);
            }
            return E_OUTOFMEMORY;
        }

        memset(&ctx, 0, sizeof(ctx));
        ctx.port = port;
        strcpy(ctx.token, token);
        ctx.jsonBody = jsonBuf.data;
        ctx.jsonLen = jsonBuf.len;
        ctx.filterIndex = self->filterIndex;

        hThread = CreateThread(NULL, 0, bridge_http_worker, &ctx, 0, NULL);
        if (hThread) {
            MSG msg;
            for (;;) {
                DWORD w = MsgWaitForMultipleObjects(1, &hThread, FALSE, INFINITE, QS_ALLINPUT);
                if (w == WAIT_OBJECT_0) {
                    break;
                }
                if (w == WAIT_OBJECT_0 + 1) {
                    while (PeekMessageW(&msg, NULL, 0, 0, PM_REMOVE)) {
                        if (msg.message == WM_QUIT) {
                            sawQuit = TRUE;
                            quitParam = msg.wParam;
                            continue;
                        }
                        TranslateMessage(&msg);
                        DispatchMessageW(&msg);
                    }
                } else {
                    break;
                }
            }
            CloseHandle(hThread);
        } else {
            bridge_http_worker(&ctx);
        }

        if (sawQuit) {
            PostQuitMessage((int)quitParam);
        }
        buf_free(&jsonBuf);

        if (ctx.outcome == BRIDGE_FALLBACK) {
            UINT pi;
            lfd_log("lfd_Show bridge requested fallback");
            for (pi = 0; pi < ctx.pathCount; pi++) {
                free_wstr_heap(&ctx.paths[pi]);
            }
            if (ctx.paths) {
                HeapFree(GetProcessHeap(), 0, ctx.paths);
            }
            if (wasEnabled) {
                EnableWindow(hwndOwner, TRUE);
                SetForegroundWindow(hwndOwner);
            }
            return lfd_fallback_show(self, hwndOwner);
        }

        if (ctx.outcome == BRIDGE_CANCEL || ctx.pathCount == 0) {
            UINT pi;
            lfd_log("lfd_Show cancelled outcome=%d paths=%u", (int)ctx.outcome, ctx.pathCount);
            for (pi = 0; pi < ctx.pathCount; pi++) {
                free_wstr_heap(&ctx.paths[pi]);
            }
            if (ctx.paths) {
                HeapFree(GetProcessHeap(), 0, ctx.paths);
            }
            hr = HRESULT_FROM_WIN32(ERROR_CANCELLED);
            break;
        }

        lfd_clear_results(self);
        self->results = ctx.paths;
        self->resultCount = ctx.pathCount;
        if (ctx.filterIndex >= 1) {
            self->filterIndex = ctx.filterIndex;
        }

        /* Trigger IFileDialogEvents::OnFileOk so .NET WinForms/WPF populate FileNames. */
        {
            int ei;
            BOOL cancelledByApp = FALSE;
            for (ei = 0; ei < LFD_MAX_EVENTS; ei++) {
                if (self->events[ei]) {
                    HRESULT evHr = self->events[ei]->lpVtbl->OnFileOk(self->events[ei], (IFileDialog *)self);
                    if (evHr == S_FALSE) {
                        cancelledByApp = TRUE;
                        break;
                    }
                }
            }
            if (!cancelledByApp) {
                lfd_log("lfd_Show succeeded paths=%u attempt=%d", self->resultCount, attempts + 1);
                hr = S_OK;
                break;
            }
        }
        hr = HRESULT_FROM_WIN32(ERROR_CANCELLED);
    }

    if (wasEnabled) {
        EnableWindow(hwndOwner, TRUE);
        SetForegroundWindow(hwndOwner);
    }
    return hr;
}

static HRESULT lfd_SetFileTypes(LinuxFileDialog *self, UINT cFileTypes, const COMDLG_FILTERSPEC *rgFilterSpec) {
    UINT i;
    if (cFileTypes > 0 && !rgFilterSpec) {
        return E_INVALIDARG;
    }
    lfd_clear_filters(self);
    if (cFileTypes == 0) {
        return S_OK;
    }
    self->filters = (OwnedFilterSpec *)HeapAlloc(
        GetProcessHeap(), HEAP_ZERO_MEMORY, cFileTypes * sizeof(OwnedFilterSpec)
    );
    if (!self->filters) {
        return E_OUTOFMEMORY;
    }
    self->filterCount = cFileTypes;
    for (i = 0; i < cFileTypes; i++) {
        self->filters[i].name = dup_wstr_heap(rgFilterSpec[i].pszName ? rgFilterSpec[i].pszName : L"");
        self->filters[i].spec = dup_wstr_heap(rgFilterSpec[i].pszSpec ? rgFilterSpec[i].pszSpec : L"*.*");
        if (!self->filters[i].name || !self->filters[i].spec) {
            lfd_clear_filters(self);
            return E_OUTOFMEMORY;
        }
    }
    return S_OK;
}

static HRESULT lfd_SetFileTypeIndex(LinuxFileDialog *self, UINT iFileType) {
    if (iFileType >= 1) {
        self->filterIndex = iFileType;
    }
    return S_OK;
}

static HRESULT lfd_GetFileTypeIndex(LinuxFileDialog *self, UINT *piFileType) {
    if (!piFileType) {
        return E_POINTER;
    }
    *piFileType = self->filterIndex;
    return S_OK;
}

static HRESULT lfd_Advise(LinuxFileDialog *self, IFileDialogEvents *pfde, DWORD *pdwCookie) {
    int i;
    if (!pfde || !pdwCookie) {
        return E_INVALIDARG;
    }
    *pdwCookie = 0;
    for (i = 0; i < LFD_MAX_EVENTS; i++) {
        if (!self->events[i]) {
            DWORD cookie = ++self->nextCookie;
            if (cookie == 0) {
                cookie = ++self->nextCookie;
            }
            pfde->lpVtbl->AddRef(pfde);
            self->events[i] = pfde;
            self->cookies[i] = cookie;
            *pdwCookie = cookie;
            return S_OK;
        }
    }
    return E_FAIL;
}

static HRESULT lfd_Unadvise(LinuxFileDialog *self, DWORD dwCookie) {
    int i;
    if (dwCookie == 0) {
        return E_INVALIDARG;
    }
    for (i = 0; i < LFD_MAX_EVENTS; i++) {
        if (self->events[i] && self->cookies[i] == dwCookie) {
            self->events[i]->lpVtbl->Release(self->events[i]);
            self->events[i] = NULL;
            self->cookies[i] = 0;
            return S_OK;
        }
    }
    return E_INVALIDARG;
}

static HRESULT lfd_SetOptions(LinuxFileDialog *self, FILEOPENDIALOGOPTIONS fos) {
    self->options = fos;
    return S_OK;
}

static HRESULT lfd_GetOptions(LinuxFileDialog *self, FILEOPENDIALOGOPTIONS *pfos) {
    if (!pfos) {
        return E_POINTER;
    }
    *pfos = self->options;
    return S_OK;
}

static HRESULT lfd_SetDefaultFolder(LinuxFileDialog *self, IShellItem *psi) {
    WCHAR *path = NULL;
    HRESULT hr = lfd_shellitem_path(psi, &path);
    if (SUCCEEDED(hr) && path) {
        free_wstr_heap(&self->defaultFolder);
        self->defaultFolder = path;
    }
    return hr;
}

static HRESULT lfd_SetFolder(LinuxFileDialog *self, IShellItem *psi) {
    WCHAR *path = NULL;
    HRESULT hr = lfd_shellitem_path(psi, &path);
    if (SUCCEEDED(hr) && path) {
        free_wstr_heap(&self->folder);
        self->folder = path;
    }
    return hr;
}

static HRESULT lfd_GetFolder(LinuxFileDialog *self, IShellItem **ppsi) {
    WCHAR *chosen = NULL;
    if (!ppsi) {
        return E_POINTER;
    }
    *ppsi = NULL;
    if (self->resultCount > 0 && self->results && self->results[0]) {
        chosen = parent_dir_heap(self->results[0]);
    }
    if (chosen) {
        *ppsi = LinuxShellItem_Create(chosen);
        free_wstr_heap(&chosen);
    } else if (self->folder && *self->folder) {
        *ppsi = LinuxShellItem_Create(self->folder);
    } else if (self->defaultFolder && *self->defaultFolder) {
        *ppsi = LinuxShellItem_Create(self->defaultFolder);
    } else {
        *ppsi = LinuxShellItem_Create(L"Z:\\");
    }
    return *ppsi ? S_OK : E_OUTOFMEMORY;
}

static HRESULT lfd_GetResult(LinuxFileDialog *self, IShellItem **ppsi) {
    if (!ppsi) {
        return E_POINTER;
    }
    *ppsi = NULL;
    if (self->resultCount == 0 || !self->results || !self->results[0]) {
        return E_FAIL;
    }
    *ppsi = LinuxShellItem_Create(self->results[0]);
    return *ppsi ? S_OK : E_OUTOFMEMORY;
}

static HRESULT lfd_SetFileName(LinuxFileDialog *self, LPCWSTR pszName) {
    free_wstr_heap(&self->fileName);
    if (pszName) {
        self->fileName = dup_wstr_heap(pszName);
        if (!self->fileName) {
            return E_OUTOFMEMORY;
        }
    }
    return S_OK;
}

static HRESULT lfd_GetFileName(LinuxFileDialog *self, LPWSTR *pszName) {
    if (!pszName) {
        return E_POINTER;
    }
    *pszName = NULL;
    if (self->resultCount > 0 && self->results && self->results[0]) {
        const WCHAR *p = self->results[0];
        const WCHAR *sep = find_last_sep(p);
        const WCHAR *base = (sep && *(sep + 1)) ? (sep + 1) : p;
        *pszName = dup_wstr_cotask(base);
    } else {
        *pszName = dup_wstr_cotask(self->fileName ? self->fileName : L"");
    }
    return *pszName ? S_OK : E_OUTOFMEMORY;
}

static HRESULT lfd_SetTitle(LinuxFileDialog *self, LPCWSTR pszTitle) {
    free_wstr_heap(&self->title);
    if (pszTitle) {
        self->title = dup_wstr_heap(pszTitle);
        if (!self->title) {
            return E_OUTOFMEMORY;
        }
    }
    return S_OK;
}

static HRESULT lfd_SetOkButtonLabel(LinuxFileDialog *self, LPCWSTR pszText) {
    free_wstr_heap(&self->okLabel);
    if (pszText) {
        self->okLabel = dup_wstr_heap(pszText);
        if (!self->okLabel) {
            return E_OUTOFMEMORY;
        }
    }
    return S_OK;
}

static HRESULT lfd_SetDefaultExtension(LinuxFileDialog *self, LPCWSTR pszDefaultExtension) {
    free_wstr_heap(&self->defaultExt);
    if (pszDefaultExtension) {
        self->defaultExt = dup_wstr_heap(pszDefaultExtension);
        if (!self->defaultExt) {
            return E_OUTOFMEMORY;
        }
    }
    return S_OK;
}

static HRESULT lfd_GetResults(LinuxFileDialog *self, IShellItemArray **ppenum) {
    if (!ppenum) {
        return E_POINTER;
    }
    *ppenum = NULL;
    if (self->resultCount == 0 || !self->results) {
        return E_FAIL;
    }
    *ppenum = LinuxShellItemArray_Create(self->results, self->resultCount);
    return *ppenum ? S_OK : E_OUTOFMEMORY;
}

static HRESULT lfd_SetSaveAsItem(LinuxFileDialog *self, IShellItem *psi) {
    WCHAR *fullPath = NULL;
    HRESULT hr = lfd_shellitem_path(psi, &fullPath);
    if (SUCCEEDED(hr) && fullPath) {
        const WCHAR *sep = find_last_sep(fullPath);
        WCHAR *dir = parent_dir_heap(fullPath);
        const WCHAR *base = (sep && *(sep + 1)) ? (sep + 1) : fullPath;
        if (dir) {
            free_wstr_heap(&self->folder);
            self->folder = dir;
        }
        if (base && *base) {
            free_wstr_heap(&self->fileName);
            self->fileName = dup_wstr_heap(base);
        }
        free_wstr_heap(&fullPath);
    }
    return hr;
}

/* -------------------------------------------------------------------------- */
/* Strictly typed COM vtable shims for IFileOpenDialog & IFileSaveDialog      */
/* -------------------------------------------------------------------------- */

#define DEFINE_FILEDIALOG_METHODS(PFX, IFACE) \
static HRESULT STDMETHODCALLTYPE PFX##_QueryInterface(IFACE *This, REFIID riid, void **ppv) { \
    return lfd_QueryInterface((LinuxFileDialog *)This, riid, ppv); \
} \
static ULONG STDMETHODCALLTYPE PFX##_AddRef(IFACE *This) { \
    return lfd_AddRef((LinuxFileDialog *)This); \
} \
static ULONG STDMETHODCALLTYPE PFX##_Release(IFACE *This) { \
    return lfd_Release((LinuxFileDialog *)This); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_Show(IFACE *This, HWND hwndOwner) { \
    return lfd_Show((LinuxFileDialog *)This, hwndOwner); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFileTypes(IFACE *This, UINT cFileTypes, const COMDLG_FILTERSPEC *rgFilterSpec) { \
    return lfd_SetFileTypes((LinuxFileDialog *)This, cFileTypes, rgFilterSpec); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFileTypeIndex(IFACE *This, UINT iFileType) { \
    return lfd_SetFileTypeIndex((LinuxFileDialog *)This, iFileType); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetFileTypeIndex(IFACE *This, UINT *piFileType) { \
    return lfd_GetFileTypeIndex((LinuxFileDialog *)This, piFileType); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_Advise(IFACE *This, IFileDialogEvents *pfde, DWORD *pdwCookie) { \
    return lfd_Advise((LinuxFileDialog *)This, pfde, pdwCookie); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_Unadvise(IFACE *This, DWORD dwCookie) { \
    return lfd_Unadvise((LinuxFileDialog *)This, dwCookie); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetOptions(IFACE *This, FILEOPENDIALOGOPTIONS fos) { \
    return lfd_SetOptions((LinuxFileDialog *)This, fos); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetOptions(IFACE *This, FILEOPENDIALOGOPTIONS *pfos) { \
    return lfd_GetOptions((LinuxFileDialog *)This, pfos); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetDefaultFolder(IFACE *This, IShellItem *psi) { \
    return lfd_SetDefaultFolder((LinuxFileDialog *)This, psi); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFolder(IFACE *This, IShellItem *psi) { \
    return lfd_SetFolder((LinuxFileDialog *)This, psi); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetFolder(IFACE *This, IShellItem **ppsi) { \
    return lfd_GetFolder((LinuxFileDialog *)This, ppsi); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetCurrentSelection(IFACE *This, IShellItem **ppsi) { \
    return lfd_GetResult((LinuxFileDialog *)This, ppsi); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFileName(IFACE *This, LPCWSTR pszName) { \
    return lfd_SetFileName((LinuxFileDialog *)This, pszName); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetFileName(IFACE *This, LPWSTR *pszName) { \
    return lfd_GetFileName((LinuxFileDialog *)This, pszName); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetTitle(IFACE *This, LPCWSTR pszTitle) { \
    return lfd_SetTitle((LinuxFileDialog *)This, pszTitle); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetOkButtonLabel(IFACE *This, LPCWSTR pszText) { \
    return lfd_SetOkButtonLabel((LinuxFileDialog *)This, pszText); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFileNameLabel(IFACE *This, LPCWSTR pszLabel) { \
    (void)This; (void)pszLabel; return S_OK; \
} \
static HRESULT STDMETHODCALLTYPE PFX##_GetResult(IFACE *This, IShellItem **ppsi) { \
    return lfd_GetResult((LinuxFileDialog *)This, ppsi); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_AddPlace(IFACE *This, IShellItem *psi, FDAP fdap) { \
    (void)This; (void)psi; (void)fdap; return S_OK; \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetDefaultExtension(IFACE *This, LPCWSTR pszDefaultExtension) { \
    return lfd_SetDefaultExtension((LinuxFileDialog *)This, pszDefaultExtension); \
} \
static HRESULT STDMETHODCALLTYPE PFX##_Close(IFACE *This, HRESULT hr) { \
    (void)This; (void)hr; return S_OK; \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetClientGuid(IFACE *This, REFGUID guid) { \
    (void)This; (void)guid; return S_OK; \
} \
static HRESULT STDMETHODCALLTYPE PFX##_ClearClientData(IFACE *This) { \
    (void)This; return S_OK; \
} \
static HRESULT STDMETHODCALLTYPE PFX##_SetFilter(IFACE *This, IShellItemFilter *pFilter) { \
    (void)This; (void)pFilter; return S_OK; \
}

DEFINE_FILEDIALOG_METHODS(FOD, IFileOpenDialog)
DEFINE_FILEDIALOG_METHODS(FSD, IFileSaveDialog)

static HRESULT STDMETHODCALLTYPE FOD_GetResults(IFileOpenDialog *This, IShellItemArray **ppenum) {
    return lfd_GetResults((LinuxFileDialog *)This, ppenum);
}

static HRESULT STDMETHODCALLTYPE FOD_GetSelectedItems(IFileOpenDialog *This, IShellItemArray **ppsai) {
    return lfd_GetResults((LinuxFileDialog *)This, ppsai);
}

static HRESULT STDMETHODCALLTYPE FSD_SetSaveAsItem(IFileSaveDialog *This, IShellItem *psi) {
    return lfd_SetSaveAsItem((LinuxFileDialog *)This, psi);
}

static HRESULT STDMETHODCALLTYPE FSD_SetProperties(IFileSaveDialog *This, IPropertyStore *pStore) {
    (void)This; (void)pStore;
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE FSD_SetCollectedProperties(IFileSaveDialog *This, IPropertyDescriptionList *pList, BOOL fAppendDefault) {
    (void)This; (void)pList; (void)fAppendDefault;
    return S_OK;
}

static HRESULT STDMETHODCALLTYPE FSD_GetProperties(IFileSaveDialog *This, IPropertyStore **ppStore) {
    (void)This;
    if (ppStore) { *ppStore = NULL; }
    return E_NOTIMPL;
}

static HRESULT STDMETHODCALLTYPE FSD_ApplyProperties(
    IFileSaveDialog *This, IShellItem *psi, IPropertyStore *pStore, HWND hwnd, IFileOperationProgressSink *pSink
) {
    (void)This; (void)psi; (void)pStore; (void)hwnd; (void)pSink;
    return S_OK;
}

static IFileOpenDialogVtbl g_fileOpenDialogVtbl = {
    FOD_QueryInterface,
    FOD_AddRef,
    FOD_Release,
    FOD_Show,
    FOD_SetFileTypes,
    FOD_SetFileTypeIndex,
    FOD_GetFileTypeIndex,
    FOD_Advise,
    FOD_Unadvise,
    FOD_SetOptions,
    FOD_GetOptions,
    FOD_SetDefaultFolder,
    FOD_SetFolder,
    FOD_GetFolder,
    FOD_GetCurrentSelection,
    FOD_SetFileName,
    FOD_GetFileName,
    FOD_SetTitle,
    FOD_SetOkButtonLabel,
    FOD_SetFileNameLabel,
    FOD_GetResult,
    FOD_AddPlace,
    FOD_SetDefaultExtension,
    FOD_Close,
    FOD_SetClientGuid,
    FOD_ClearClientData,
    FOD_SetFilter,
    FOD_GetResults,
    FOD_GetSelectedItems
};

static IFileSaveDialogVtbl g_fileSaveDialogVtbl = {
    FSD_QueryInterface,
    FSD_AddRef,
    FSD_Release,
    FSD_Show,
    FSD_SetFileTypes,
    FSD_SetFileTypeIndex,
    FSD_GetFileTypeIndex,
    FSD_Advise,
    FSD_Unadvise,
    FSD_SetOptions,
    FSD_GetOptions,
    FSD_SetDefaultFolder,
    FSD_SetFolder,
    FSD_GetFolder,
    FSD_GetCurrentSelection,
    FSD_SetFileName,
    FSD_GetFileName,
    FSD_SetTitle,
    FSD_SetOkButtonLabel,
    FSD_SetFileNameLabel,
    FSD_GetResult,
    FSD_AddPlace,
    FSD_SetDefaultExtension,
    FSD_Close,
    FSD_SetClientGuid,
    FSD_ClearClientData,
    FSD_SetFilter,
    FSD_SetSaveAsItem,
    FSD_SetProperties,
    FSD_SetCollectedProperties,
    FSD_GetProperties,
    FSD_ApplyProperties
};

static HRESULT LinuxFileDialog_Create(BOOL isSave, REFIID riid, void **ppv) {
    LinuxFileDialog *dlg = (LinuxFileDialog *)HeapAlloc(
        GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(LinuxFileDialog)
    );
    HRESULT hr;
    if (!dlg) {
        return E_OUTOFMEMORY;
    }
    dlg->lpVtbl = isSave ? (void *)&g_fileSaveDialogVtbl : (void *)&g_fileOpenDialogVtbl;
    dlg->refCount = 1;
    dlg->isSave = isSave;
    dlg->filterIndex = 1;
    dlg->options = isSave
        ? (FILEOPENDIALOGOPTIONS)(0x00000002UL | 0x00000800UL | 0x00008000UL) /* FOS_OVERWRITEPROMPT | FOS_PATHMUSTEXIST | FOS_NOREADONLYRETURN */
        : (FILEOPENDIALOGOPTIONS)(0x00000800UL | 0x00001000UL);               /* FOS_PATHMUSTEXIST | FOS_FILEMUSTEXIST */
    InterlockedIncrement(&g_moduleRefCount);

    hr = lfd_QueryInterface(dlg, riid, ppv);
    lfd_Release(dlg);
    return hr;
}

/* -------------------------------------------------------------------------- */
/* COM ClassFactory + DLL exports                                             */
/* -------------------------------------------------------------------------- */

typedef struct {
    IClassFactory iface;
    LONG refCount;
    BOOL isSave;
} LfdClassFactory;

static HRESULT STDMETHODCALLTYPE LCF_QueryInterface(IClassFactory *This, REFIID riid, void **ppv) {
    if (!ppv) {
        return E_POINTER;
    }
    *ppv = NULL;
    if (guid_eq(riid, &LFD_IID_IUnknown) || guid_eq(riid, &LFD_IID_IClassFactory)) {
        *ppv = This;
        This->lpVtbl->AddRef(This);
        return S_OK;
    }
    return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE LCF_AddRef(IClassFactory *This) {
    LfdClassFactory *self = (LfdClassFactory *)This;
    return (ULONG)InterlockedIncrement(&self->refCount);
}

static ULONG STDMETHODCALLTYPE LCF_Release(IClassFactory *This) {
    LfdClassFactory *self = (LfdClassFactory *)This;
    LONG rc = InterlockedDecrement(&self->refCount);
    if (rc == 0) {
        HeapFree(GetProcessHeap(), 0, self);
        InterlockedDecrement(&g_moduleRefCount);
    }
    return (ULONG)rc;
}

static HRESULT STDMETHODCALLTYPE LCF_CreateInstance(
    IClassFactory *This, IUnknown *pUnkOuter, REFIID riid, void **ppvObject
) {
    LfdClassFactory *self = (LfdClassFactory *)This;
    if (!ppvObject) {
        return E_POINTER;
    }
    *ppvObject = NULL;
    if (pUnkOuter != NULL) {
        return CLASS_E_NOAGGREGATION;
    }
    return LinuxFileDialog_Create(self->isSave, riid, ppvObject);
}

static HRESULT STDMETHODCALLTYPE LCF_LockServer(IClassFactory *This, BOOL fLock) {
    (void)This;
    if (fLock) {
        InterlockedIncrement(&g_moduleRefCount);
    } else {
        InterlockedDecrement(&g_moduleRefCount);
    }
    return S_OK;
}

static IClassFactoryVtbl g_classFactoryVtbl = {
    LCF_QueryInterface,
    LCF_AddRef,
    LCF_Release,
    LCF_CreateInstance,
    LCF_LockServer
};

HRESULT STDAPICALLTYPE DllGetClassObject(REFCLSID rclsid, REFIID riid, LPVOID *ppv) {
    LfdClassFactory *cf;
    HRESULT hr;
    BOOL isSave;

    if (!ppv) {
        return E_POINTER;
    }
    *ppv = NULL;

    if (guid_eq(rclsid, &LFD_CLSID_FileOpenDialog)) {
        lfd_log("DllGetClassObject FileOpenDialog");
        isSave = FALSE;
    } else if (guid_eq(rclsid, &LFD_CLSID_FileSaveDialog)) {
        lfd_log("DllGetClassObject FileSaveDialog");
        isSave = TRUE;
    } else {
        lfd_log("DllGetClassObject unknown CLSID");
        return CLASS_E_CLASSNOTAVAILABLE;
    }

    cf = (LfdClassFactory *)HeapAlloc(GetProcessHeap(), HEAP_ZERO_MEMORY, sizeof(LfdClassFactory));
    if (!cf) {
        return E_OUTOFMEMORY;
    }
    cf->iface.lpVtbl = &g_classFactoryVtbl;
    cf->refCount = 1;
    cf->isSave = isSave;
    InterlockedIncrement(&g_moduleRefCount);

    hr = cf->iface.lpVtbl->QueryInterface(&cf->iface, riid, ppv);
    cf->iface.lpVtbl->Release(&cf->iface);
    return hr;
}

HRESULT STDAPICALLTYPE DllCanUnloadNow(void) {
    return (g_moduleRefCount == 0) ? S_OK : S_FALSE;
}
