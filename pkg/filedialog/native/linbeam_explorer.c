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
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <wchar.h>

static int has_ci_flag(const WCHAR *s, const WCHAR *flag) {
    size_t flen = wcslen(flag);
    const WCHAR *p;
    if (!s || flen == 0) {
        return 0;
    }
    for (p = s; *p; p++) {
        if (_wcsnicmp(p, flag, flen) == 0) {
            WCHAR prev = (p == s) ? L' ' : *(p - 1);
            WCHAR next = p[flen];
            if ((prev == L' ' || prev == L'\t') &&
                (next == L'\0' || next == L' ' || next == L'\t' || next == L'=' || next == L',')) {
                return 1;
            }
        }
    }
    return 0;
}

static int file_exists_w(const WCHAR *path) {
    DWORD a = GetFileAttributesW(path);
    return (a != INVALID_FILE_ATTRIBUTES) && !(a & FILE_ATTRIBUTE_DIRECTORY);
}

static void launch_real_wine_explorer(const WCHAR *cmdLine) {
    WCHAR selfPath[MAX_PATH];
    WCHAR winDir[MAX_PATH];
    WCHAR sysDir[MAX_PATH];
    WCHAR candidates[2][MAX_PATH];
    int count = 0;
    int i;

    selfPath[0] = L'\0';
    GetModuleFileNameW(NULL, selfPath, MAX_PATH);

    if (GetWindowsDirectoryW(winDir, MAX_PATH - 20) > 0) {
        wcscpy(candidates[count], winDir);
        wcscat(candidates[count], L"\\explorer.exe");
        count++;
    }
    if (GetSystemDirectoryW(sysDir, MAX_PATH - 20) > 0) {
        wcscpy(candidates[count], sysDir);
        wcscat(candidates[count], L"\\explorer.exe");
        count++;
    }

    for (i = 0; i < count; i++) {
        if (selfPath[0] && _wcsicmp(candidates[i], selfPath) == 0) {
            continue;
        }
        if (file_exists_w(candidates[i])) {
            size_t len = wcslen(candidates[i]) + (cmdLine ? wcslen(cmdLine) : 0) + 16;
            WCHAR *fullCmd = (WCHAR *)HeapAlloc(GetProcessHeap(), 0, len * sizeof(WCHAR));
            STARTUPINFOW si;
            PROCESS_INFORMATION pi;
            if (!fullCmd) {
                return;
            }
            wcscpy(fullCmd, L"\"");
            wcscat(fullCmd, candidates[i]);
            wcscat(fullCmd, L"\"");
            if (cmdLine && *cmdLine) {
                wcscat(fullCmd, L" ");
                wcscat(fullCmd, cmdLine);
            }
            memset(&si, 0, sizeof(si));
            memset(&pi, 0, sizeof(pi));
            si.cb = sizeof(si);
            if (CreateProcessW(candidates[i], fullCmd, NULL, NULL, FALSE, 0, NULL, NULL, &si, &pi)) {
                CloseHandle(pi.hThread);
                CloseHandle(pi.hProcess);
                HeapFree(GetProcessHeap(), 0, fullCmd);
                return;
            }
            HeapFree(GetProcessHeap(), 0, fullCmd);
        }
    }
}

static int read_bridge_config(int *outPort, char *outToken, size_t tokenCap) {
    WCHAR disableEnv[16];
    WCHAR wPort[32];
    WCHAR wTok[256];
    WCHAR winDir[MAX_PATH];
    WCHAR cfgPath[MAX_PATH];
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

    if (GetEnvironmentVariableW(L"LINBEAM_NATIVE_DIALOG", disableEnv, 16) > 0 &&
        wcscmp(disableEnv, L"0") == 0) {
        return 0;
    }

    if (GetEnvironmentVariableW(L"LINBEAM_DIALOG_PORT", wPort, 32) > 0 &&
        GetEnvironmentVariableW(L"LINBEAM_DIALOG_TOKEN", wTok, 256) > 0) {
        portVal = _wtoi(wPort);
        if (portVal > 0 && portVal <= 65535) {
            int conv = WideCharToMultiByte(CP_UTF8, 0, wTok, -1, outToken, (int)tokenCap, NULL, NULL);
            if (conv > 1) {
                *outPort = portVal;
                return 1;
            }
        }
    }

    {
        DWORD n = GetWindowsDirectoryW(winDir, MAX_PATH - 32);
        if (n == 0 || n >= MAX_PATH - 32) {
            return 0;
        }
        wcscpy(cfgPath, winDir);
        wcscat(cfgPath, L"\\linbeam_dialog.cfg");
    }
    hFile = CreateFileW(cfgPath, GENERIC_READ, FILE_SHARE_READ | FILE_SHARE_WRITE, NULL, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, NULL);
    if (hFile == INVALID_HANDLE_VALUE) {
        return 0;
    }
    if (!ReadFile(hFile, buf, sizeof(buf) - 1, &readBytes, NULL) || readBytes == 0) {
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
        return 0;
    }
    strcpy(outToken, line2);
    *outPort = portVal;
    return 1;
}

static char *json_escape_wstr(const WCHAR *ws) {
    int u8len;
    char *u8;
    const unsigned char *p;
    size_t cap;
    char *out;
    size_t di = 0;
    static const char hex[] = "0123456789abcdef";

    if (!ws || !*ws) {
        out = (char *)HeapAlloc(GetProcessHeap(), 0, 1);
        if (out) { out[0] = '\0'; }
        return out;
    }
    u8len = WideCharToMultiByte(CP_UTF8, 0, ws, -1, NULL, 0, NULL, NULL);
    if (u8len <= 0) {
        return NULL;
    }
    u8 = (char *)HeapAlloc(GetProcessHeap(), 0, (size_t)u8len);
    if (!u8) {
        return NULL;
    }
    if (WideCharToMultiByte(CP_UTF8, 0, ws, -1, u8, u8len, NULL, NULL) <= 0) {
        HeapFree(GetProcessHeap(), 0, u8);
        return NULL;
    }

    cap = (size_t)u8len * 6 + 4;
    out = (char *)HeapAlloc(GetProcessHeap(), 0, cap);
    if (!out) {
        HeapFree(GetProcessHeap(), 0, u8);
        return NULL;
    }

    p = (const unsigned char *)u8;
    while (*p) {
        unsigned char c = *p++;
        switch (c) {
            case '\\': out[di++] = '\\'; out[di++] = '\\'; break;
            case '"':  out[di++] = '\\'; out[di++] = '"';  break;
            case '\b': out[di++] = '\\'; out[di++] = 'b';  break;
            case '\f': out[di++] = '\\'; out[di++] = 'f';  break;
            case '\n': out[di++] = '\\'; out[di++] = 'n';  break;
            case '\r': out[di++] = '\\'; out[di++] = 'r';  break;
            case '\t': out[di++] = '\\'; out[di++] = 't';  break;
            default:
                if (c < 0x20) {
                    out[di++] = '\\';
                    out[di++] = 'u';
                    out[di++] = '0';
                    out[di++] = '0';
                    out[di++] = hex[(c >> 4) & 0xF];
                    out[di++] = hex[c & 0xF];
                } else {
                    out[di++] = (char)c;
                }
                break;
        }
    }
    out[di] = '\0';
    HeapFree(GetProcessHeap(), 0, u8);
    return out;
}

static void parse_explorer_target(const WCHAR *cmdLine, const WCHAR **outPathStart, size_t *outLen, int *outSelect) {
    const WCHAR *p = cmdLine;
    const WCHAR *end;
    size_t len;

    *outSelect = 0;
    *outPathStart = L"";
    *outLen = 0;

    if (!p) {
        return;
    }
    while (*p == L' ' || *p == L'\t') {
        p++;
    }
    if (!*p) {
        return;
    }

    if (_wcsnicmp(p, L"/select,", 8) == 0) {
        *outSelect = 1;
        p += 8;
        while (*p == L' ' || *p == L'\t') {
            p++;
        }
    } else if (_wcsnicmp(p, L"/e,", 3) == 0 || _wcsnicmp(p, L"/n,", 3) == 0) {
        p += 3;
        while (*p == L' ' || *p == L'\t') {
            p++;
        }
    }

    len = wcslen(p);
    while (len > 0 && (p[len - 1] == L' ' || p[len - 1] == L'\t')) {
        len--;
    }
    if (len >= 2 && p[0] == L'"' && p[len - 1] == L'"') {
        p++;
        len -= 2;
    }

    if (len >= 2 && p[0] == L':' && p[1] == L':') {
        *outPathStart = L"";
        *outLen = 0;
        *outSelect = 0;
        return;
    }

    /* Skip leading unrequested switch flags if passed without /select, */
    if (!*outSelect && len > 0 && p[0] == L'/') {
        end = p;
        while (*end && *end != L' ') {
            end++;
        }
        p = end;
        while (*p == L' ' || *p == L'\t') {
            p++;
        }
        len = wcslen(p);
        while (len > 0 && (p[len - 1] == L' ' || p[len - 1] == L'\t')) {
            len--;
        }
        if (len >= 2 && p[0] == L'"' && p[len - 1] == L'"') {
            p++;
            len -= 2;
        }
    }

    *outPathStart = p;
    *outLen = len;
}

static int send_reveal_request(int port, const char *token, const WCHAR *targetPath, int selectItem) {
    char *escPath;
    char *body;
    size_t bodyLen;
    char hdr[512];
    int hdrLen;
    WSADATA wsa;
    SOCKET sock;
    struct sockaddr_in addr;
    size_t sentTotal = 0;
    char resp[2048];
    size_t respLen = 0;
    const char *respBody;

    escPath = json_escape_wstr(targetPath);
    if (!escPath) {
        return 0;
    }

    bodyLen = strlen(escPath) + 64;
    body = (char *)HeapAlloc(GetProcessHeap(), 0, bodyLen);
    if (!body) {
        HeapFree(GetProcessHeap(), 0, escPath);
        return 0;
    }
    sprintf(body, "{\"path\":\"%s\",\"select\":%s}", escPath, selectItem ? "true" : "false");
    HeapFree(GetProcessHeap(), 0, escPath);
    bodyLen = strlen(body);

    if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0) {
        HeapFree(GetProcessHeap(), 0, body);
        return 0;
    }

    sock = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP);
    if (sock == INVALID_SOCKET) {
        WSACleanup();
        HeapFree(GetProcessHeap(), 0, body);
        return 0;
    }

    memset(&addr, 0, sizeof(addr));
    addr.sin_family = AF_INET;
    addr.sin_port = htons((u_short)port);
    addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK);

    if (connect(sock, (struct sockaddr *)&addr, sizeof(addr)) != 0) {
        closesocket(sock);
        WSACleanup();
        HeapFree(GetProcessHeap(), 0, body);
        return 0;
    }

    hdrLen = sprintf(
        hdr,
        "POST /reveal HTTP/1.1\r\n"
        "Host: 127.0.0.1:%d\r\n"
        "X-Linbeam-Token: %s\r\n"
        "Content-Type: application/json; charset=utf-8\r\n"
        "Content-Length: %lu\r\n"
        "Connection: close\r\n\r\n",
        port, token, (unsigned long)bodyLen
    );

    if (send(sock, hdr, hdrLen, 0) != hdrLen) {
        closesocket(sock);
        WSACleanup();
        HeapFree(GetProcessHeap(), 0, body);
        return 0;
    }

    while (sentTotal < bodyLen) {
        int chunk = send(sock, body + sentTotal, (int)(bodyLen - sentTotal), 0);
        if (chunk <= 0) {
            closesocket(sock);
            WSACleanup();
            HeapFree(GetProcessHeap(), 0, body);
            return 0;
        }
        sentTotal += (size_t)chunk;
    }
    HeapFree(GetProcessHeap(), 0, body);

    while (respLen < sizeof(resp) - 1) {
        int n = recv(sock, resp + respLen, (int)(sizeof(resp) - 1 - respLen), 0);
        if (n <= 0) {
            break;
        }
        respLen += (size_t)n;
    }
    resp[respLen] = '\0';

    closesocket(sock);
    WSACleanup();

    if (strncmp(resp, "HTTP/1.", 7) != 0) {
        return 0;
    }
    {
        const char *sp = strchr(resp, ' ');
        if (!sp || atoi(sp + 1) != 200) {
            return 0;
        }
    }
    respBody = strstr(resp, "\r\n\r\n");
    if (!respBody) {
        return 0;
    }
    return strstr(respBody + 4, "STATUS=ok") != NULL;
}

int WINAPI wWinMain(HINSTANCE hInstance, HINSTANCE hPrevInstance, LPWSTR lpCmdLine, int nShowCmd) {
    int port = 0;
    char token[256];
    const WCHAR *targetStart = NULL;
    size_t targetLen = 0;
    int selectItem = 0;
    WCHAR *targetCopy = NULL;
    int ok = 0;

    (void)hInstance;
    (void)hPrevInstance;
    (void)nShowCmd;

    if (has_ci_flag(lpCmdLine, L"/desktop") || has_ci_flag(lpCmdLine, L"/root") ||
        !read_bridge_config(&port, token, sizeof(token))) {
        launch_real_wine_explorer(lpCmdLine);
        return 0;
    }

    parse_explorer_target(lpCmdLine, &targetStart, &targetLen, &selectItem);
    targetCopy = (WCHAR *)HeapAlloc(GetProcessHeap(), 0, (targetLen + 1) * sizeof(WCHAR));
    if (targetCopy) {
        if (targetLen > 0) {
            memcpy(targetCopy, targetStart, targetLen * sizeof(WCHAR));
        }
        targetCopy[targetLen] = L'\0';
        ok = send_reveal_request(port, token, targetCopy, selectItem);
        HeapFree(GetProcessHeap(), 0, targetCopy);
    }

    if (!ok) {
        launch_real_wine_explorer(lpCmdLine);
    }
    return 0;
}
