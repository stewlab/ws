package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"testing/fstest"
	"ws/internal/runtime"

	"ws/internal/template"
)

func TestWebServerEndpointsAndSecurity(t *testing.T) {
	wsDir := t.TempDir()
	dotWS := filepath.Join(wsDir, ".ws")
	if err := os.MkdirAll(dotWS, 0755); err != nil {
		t.Fatal(err)
	}

	configToml := `
version = "1"
default_profile = "default"

[security]
default_exposure = "localhost"
sandbox = "standard"

[defaults]
container_name = "ws-web-test"
os = "arch"
# Path-form runtime: resolution must not depend on module discovery at
# all (the registry can be empty in a test binary), and a ".test"
# binary switches the server exec path to local "sh -c" (server.go).
runtime = "RUNTIME_BIN_PLACEHOLDER"

[services.test-daemon]
port = "8084"
exposure = "localhost"
description = "Test Web Daemon"
command = ["echo", "web"]
`
	// Hermetic runtime: resolution must succeed on every platform (the
	// darwin CI runner has no engine installed), and a `.test` binary
	// makes the server's exec path run `sh -c` locally (see server.go)
	// instead of shelling out to a real engine.
	stubRuntime := filepath.Join(dotWS, "stub-runtime.test")
	if err := os.WriteFile(stubRuntime, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	configToml = strings.Replace(configToml, "RUNTIME_BIN_PLACEHOLDER", stubRuntime, 1)
	if err := os.WriteFile(filepath.Join(dotWS, "config.toml"), []byte(configToml), 0644); err != nil {
		t.Fatal(err)
	}
	// Belt: even if config loading were to fall back to defaults (runtime
	// "auto"), the env override still resolves the stub — resolution must
	// succeed on engine-less hosts no matter which layer wins.
	t.Setenv("WS_RUNTIME", stubRuntime)
	// Pinpoint: if resolution ever breaks again on a runner, this names
	// the failing stage instead of surfacing as an opaque HTTP 500.
	if _, _, _, rErr := runtime.Resolve("", stubRuntime); rErr != nil {
		t.Fatalf("stub runtime must resolve before the endpoint is exercised: %v", rErr)
	}

	indexHTML := `<!DOCTYPE html><html><head><title>Test ws Web</title></head><body><h1>ws Web</h1></body></html>`
	if err := os.WriteFile(filepath.Join(wsDir, "index.html"), []byte(indexHTML), 0644); err != nil {
		t.Fatal(err)
	}

	sc := ServerConfig{
		WorkspaceRoot: wsDir,
		ProfileName:   "default",
		ConfigPath:    filepath.Join(dotWS, "config.toml"),
		Port:          "8484",
		Exposure:      "localhost",
		Version:       "test-v1",
		SpodVersion:   "0.3.0",
	}

	handler := NewHandler(sc)

	// 1. Test GET /api/v1/status
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/v1/status", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/status failed with code %d: %s", rec.Code, rec.Body.String())
	}
	var statusMap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &statusMap); err != nil {
		t.Fatalf("failed to decode /api/v1/status JSON: %v", err)
	}
	if statusMap["version"] != "test-v1" {
		t.Errorf("expected version test-v1, got %v", statusMap["version"])
	}
	if statusMap["exposure"] != "localhost" {
		t.Errorf("expected exposure localhost, got %v", statusMap["exposure"])
	}

	// 2. Test GET /api/v1/services
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/services", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/services failed with code %d", rec.Code)
	}

	// 3. Test GET /api/v1/modules
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/modules", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/modules failed with code %d", rec.Code)
	}

	// 4. Test GET /api/v1/security
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/security", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/security failed with code %d", rec.Code)
	}

	// 5. Test GET /api/v1/config
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/config", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/config failed with code %d", rec.Code)
	}

	// 6. Test GET / serves index.html
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / failed with code %d", rec.Code)
	}
	if rec.Body.String() != indexHTML {
		t.Errorf("expected index.html content, got %s", rec.Body.String())
	}

	// 6b. Test GET / serves .ws/site/index.html preferentially over root index.html
	if err := os.MkdirAll(filepath.Join(dotWS, "site"), 0755); err != nil {
		t.Fatal(err)
	}
	customSiteHTML := `<!DOCTYPE html><html><body><h1>Custom .ws/site/index.html</h1></body></html>`
	if err := os.WriteFile(filepath.Join(dotWS, "site", "index.html"), []byte(customSiteHTML), 0644); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / failed with code %d", rec.Code)
	}
	if rec.Body.String() != customSiteHTML {
		t.Errorf("expected .ws/site/index.html content, got %s", rec.Body.String())
	}

	// 7. Test Directory Traversal Prevention: GET /../../etc/passwd -> 403 or redirect
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/../../etc/passwd", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusTemporaryRedirect {
		t.Errorf("expected 403 Forbidden or 307 Redirect on directory traversal, got %d", rec.Code)
	}

	// 8. Test Embedded Documentation Fallback when README.md and docs/LUA_API.md are not in WorkspaceRoot
	template.SetFS(fstest.MapFS{
		"README.md":       &fstest.MapFile{Data: []byte("# Embedded ws README")},
		"docs/LUA_API.md": &fstest.MapFile{Data: []byte("# Embedded Lua API")},
	})
	t.Cleanup(func() { template.SetFS(nil) })

	for _, docPath := range []string{"/README.md", "/docs/LUA_API.md"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest("GET", docPath, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 OK from embedded fallback for %s, got %d", docPath, rec.Code)
		}
	}

	// 8b. Test GET /api/v1/docs
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/docs", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for /api/v1/docs, got %d", rec.Code)
	}
	var docsResp struct {
		Files []string `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &docsResp); err != nil {
		t.Fatalf("failed to parse /api/v1/docs json: %v", err)
	}
	foundLua := false
	for _, f := range docsResp.Files {
		if strings.HasSuffix(f, "LUA_API.md") {
			foundLua = true
			break
		}
	}
	if !foundLua {
		t.Errorf("expected /api/v1/docs to include docs/LUA_API.md, got %v", docsResp.Files)
	}

	// 9. Test POST /api/v1/exec
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/v1/exec", bytes.NewBufferString(`{"command":"echo hello-from-web-exec"}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/exec failed with code %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "hello-from-web-exec") {
		t.Errorf("expected /api/v1/exec output to contain hello-from-web-exec, got: %s", rec.Body.String())
	}

	// 10. Test Token Authentication Enforcement
	tok, err := GenerateToken()
	if err != nil || len(tok) != 32 {
		t.Fatalf("expected 32-char hex token, got %q (%v)", tok, err)
	}
	authSC := sc
	authSC.Token = tok
	authHandler := NewHandler(authSC)

	// Unauthenticated request to API -> 401
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/status", nil)
	authHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized without token, got %d", rec.Code)
	}

	// Authenticated via Authorization: Bearer <token> -> 200
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/api/v1/status", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	authHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with valid Bearer token, got %d", rec.Code)
	}

	// Authenticated via ?token=<token> on / -> sets cookie and redirects (302)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/?token="+tok, nil)
	authHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 Found redirect on /?token=..., got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != "ws_token" || cookies[0].Value != tok {
		t.Fatalf("expected ws_token cookie to be set, got %+v", cookies)
	}

	// 11. Test PTY execution and interactive command normalization (e.g. top -> batch snapshot)
	if got := normalizeInteractiveCommand("top"); !strings.Contains(got, "top -b -n 1") {
		t.Errorf("expected bare 'top' to normalize to batch mode, got %q", got)
	}
	if cleaned := stripANSI("\x1b[32mhello\x1b[0m\r\n"); cleaned != "hello\n" {
		t.Errorf("expected stripANSI to remove ANSI codes and CRLF, got %q", cleaned)
	}
}

func TestTemplateSitesIndexHTML_DocsSubmenusAndMargins(t *testing.T) {
	templatePath := filepath.Join("..", "..", "templates", "sites", "index.html")
	content, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatalf("failed to read %s: %v", templatePath, err)
	}
	s := string(content)

	// Check submenu & folder styling classes exist
	requiredClasses := []string{
		".docs-folder-item",
		".docs-folder",
		".docs-folder-summary",
		".docs-folder-children",
		".folder-caret",
		".folder-count",
	}
	for _, cls := range requiredClasses {
		if !strings.Contains(s, cls) {
			t.Errorf("expected %s to contain class %q", templatePath, cls)
		}
	}

	// Check JS logic for building folder tree and nav active states
	requiredJS := []string{
		"buildDocsNav",
		"updateNavFolderStates",
		"syncFolderOpenStatesForDesign",
	}
	for _, fn := range requiredJS {
		if !strings.Contains(s, fn) {
			t.Errorf("expected %s to contain function %q", templatePath, fn)
		}
	}

	// Check that amber-phosphor, nordic-slate, gruvbox-editorial have flex-start (not space-between)
	if strings.Contains(s, `[data-design="amber-phosphor"] .docs-sidebar {
      grid-column: 1 / -1;
      position: sticky;
      top: 3.75rem;
      z-index: 95;
      max-height: none;
      display: flex;
      align-items: center;
      justify-content: space-between;`) {
		t.Errorf("amber-phosphor .docs-sidebar still has justify-content: space-between")
	}

	// Verify root index.html is in sync with templates/sites/index.html
	rootPath := filepath.Join("..", "..", "index.html")
	rootContent, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatalf("failed to read %s: %v", rootPath, err)
	}
	if string(rootContent) != s {
		t.Errorf("root index.html is out of sync with %s", templatePath)
	}
}

func TestProxyHandler_SharedTokenAuth(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("backend-ok:" + r.URL.Path))
	}))
	defer backend.Close()

	tok := "aabbccddeeff00112233445566778899"
	proxyHandler, err := NewProxyHandler(ProxyConfig{
		Name:      "forgejo",
		TargetURL: backend.URL,
		Token:     tok,
	})
	if err != nil {
		t.Fatalf("NewProxyHandler failed: %v", err)
	}

	// 1. Unauthenticated browser request -> 401 login page
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	req.Header.Set("Accept", "text/html")
	proxyHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "Token Required") {
		t.Fatalf("expected 401 HTML login form for unauthenticated browser, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Unlock via ?token=<tok> -> sets ws_token cookie and redirects
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/?token="+tok, nil)
	req.RemoteAddr = "192.168.1.50:54321"
	req.Header.Set("Accept", "text/html")
	proxyHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on ?token= unlock, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != "ws_token" || cookies[0].Value != tok {
		t.Fatalf("expected ws_token cookie to be set, got %+v", cookies)
	}

	// 3. Subsequent request with ws_token cookie -> 200 OK from backend
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/explore/repos", nil)
	req.RemoteAddr = "192.168.1.50:54321"
	req.Header.Set("Accept", "text/html")
	req.AddCookie(cookies[0])
	proxyHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "backend-ok:/explore/repos" {
		t.Fatalf("expected 200 OK with ws_token cookie, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestWebServerTemplatePrecedenceAndBackup(t *testing.T) {
	embeddedHTML := "<!DOCTYPE html><html><head><title>Embedded Updated</title></head><body><div id=\"cfgTargetProfile\">default</div><div data-design=\"test\"></div></body></html>"
	mockFS := fstest.MapFS{
		"templates/sites/index.html": &fstest.MapFile{Data: []byte(embeddedHTML)},
	}
	template.SetFS(mockFS)
	t.Cleanup(func() { template.SetFS(nil) })

	// Case 1: Customized .ws/site/index.html is PRESERVED, no .bak created
	wsDir1 := t.TempDir()
	siteDir1 := filepath.Join(wsDir1, ".ws", "site")
	if err := os.MkdirAll(siteDir1, 0755); err != nil {
		t.Fatal(err)
	}
	customHTML := "<!DOCTYPE html><html><body>My Custom Documentation Site</body></html>"
	if err := os.WriteFile(filepath.Join(siteDir1, "index.html"), []byte(customHTML), 0644); err != nil {
		t.Fatal(err)
	}

	h1 := NewHandler(ServerConfig{
		WorkspaceRoot: wsDir1,
		ConfigPath:    filepath.Join(wsDir1, ".ws", "config.toml"),
		NoAuth:        true,
	})
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest("GET", "/", nil)
	h1.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec1.Code)
	}
	if rec1.Body.String() != customHTML {
		t.Fatalf("expected customized site to be served verbatim, got: %s", rec1.Body.String())
	}
	if _, err := os.Stat(filepath.Join(siteDir1, "index.html.bak")); err == nil {
		t.Error("expected NO .bak file created for custom site")
	}

	// Case 2: Generated unmodified template is safely backed up to .bak and refreshed
	wsDir2 := t.TempDir()
	siteDir2 := filepath.Join(wsDir2, ".ws", "site")
	if err := os.MkdirAll(siteDir2, 0755); err != nil {
		t.Fatal(err)
	}
	oldGeneratedHTML := "<!DOCTYPE html><html><body><span id=\"cfgTargetProfile\">old</span><div data-design=\"old\">old</div></body></html>"
	if err := os.WriteFile(filepath.Join(siteDir2, "index.html"), []byte(oldGeneratedHTML), 0644); err != nil {
		t.Fatal(err)
	}

	h2 := NewHandler(ServerConfig{
		WorkspaceRoot: wsDir2,
		ConfigPath:    filepath.Join(wsDir2, ".ws", "config.toml"),
		NoAuth:        true,
	})
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest("GET", "/", nil)
	h2.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec2.Code)
	}
	if rec2.Body.String() != embeddedHTML {
		t.Fatalf("expected refreshed embedded template, got: %s", rec2.Body.String())
	}
	bakData, err := os.ReadFile(filepath.Join(siteDir2, "index.html.bak"))
	if err != nil {
		t.Fatalf("expected .bak file to exist: %v", err)
	}
	if string(bakData) != oldGeneratedHTML {
		t.Fatalf("expected .bak file to retain old content, got: %s", string(bakData))
	}
}
