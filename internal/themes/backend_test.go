package themes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/site"
	ginmiddleware "github.com/practacu/practacu-press/internal/transport/http/gin/middleware"
)

type stubDesign struct {
	document []byte
	err      error
}

func (s stubDesign) Customization(context.Context, string) (site.Customization, error) {
	return site.Customization{Document: s.document}, s.err
}

func inspectRouter(t *testing.T, service Service, design CustomizationReader, canManage bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(ginmiddleware.ErrorHandler(nil))
	handler := NewHandler(service, HandlerConfig{
		Principal: func(c *gin.Context) (string, bool) {
			role, ok := c.Get(testRoleKey)
			if !ok {
				return "", false
			}
			return role.(string), true
		},
		Sites: design,
		CanManageSite: func(*gin.Context, string) bool {
			return canManage
		},
	})
	handler.Routes(router, func(c *gin.Context) {
		if role := c.GetHeader("X-Test-Role"); role != "" {
			c.Set(testRoleKey, role)
		}
		c.Next()
	})
	return router
}

func TestInspectReturnsDetectedComponents(t *testing.T) {
	service := &fakeService{items: []CatalogTheme{{ID: "aurora", Name: "Aurora"}}}
	service.theme = &InstalledTheme{
		Manifest: Manifest{
			ID:    "aurora",
			Pages: Pages{Home: "index.html"},
		},
		Capabilities: Capabilities{Home: true},
	}
	service.source = []byte(markedPage)
	document := []byte(`{"active_theme":"aurora"}`)
	router := inspectRouter(t, service, stubDesign{document: document}, true)

	request := httptest.NewRequest(http.MethodGet, "/sites/s1/theme-inspection?page=home", nil)
	request.Header.Set("X-Test-Role", "site_admin")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	require.Contains(t, body, `"supported":true`)
	require.Contains(t, body, `"components"`)
	require.Contains(t, body, `"title"`)
}

func TestInspectRequiresManageSite(t *testing.T) {
	service := &fakeService{items: []CatalogTheme{{ID: "aurora"}}}
	router := inspectRouter(t, service, stubDesign{document: []byte(`{"active_theme":"aurora"}`)}, false)
	request := httptest.NewRequest(http.MethodGet, "/sites/s1/theme-inspection?page=home", nil)
	request.Header.Set("X-Test-Role", "site_admin")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestInspectWithoutThemeReportsReason(t *testing.T) {
	service := &fakeService{}
	router := inspectRouter(t, service, stubDesign{document: []byte(`{"active_theme":"missing"}`)}, true)
	request := httptest.NewRequest(http.MethodGet, "/sites/s1/theme-inspection?page=home", nil)
	request.Header.Set("X-Test-Role", "site_admin")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"reason":"no_theme"`)
}

func TestInspectWithoutDesignReportsNoTheme(t *testing.T) {
	service := &fakeService{}
	router := inspectRouter(t, service, stubDesign{err: site.ErrCustomizationNotFound}, true)
	request := httptest.NewRequest(http.MethodGet, "/sites/s1/theme-inspection", nil)
	request.Header.Set("X-Test-Role", "site_admin")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"reason":"no_theme"`)
}

func TestInspectInternalDesignError(t *testing.T) {
	service := &fakeService{}
	router := inspectRouter(t, service, stubDesign{err: errors.New("db down")}, true)
	request := httptest.NewRequest(http.MethodGet, "/sites/s1/theme-inspection", nil)
	request.Header.Set("X-Test-Role", "site_admin")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.NotContains(t, response.Body.String(), "db down")
}

func TestBackendManifestDerivesRoutesAndPermissions(t *testing.T) {
	theme := InstalledTheme{
		Manifest: Manifest{
			ID:      "aurora_2",
			Name:    "Aurora",
			Version: "1.2.3",
			Backend: &Backend{
				Entry:       "theme.wasm",
				TimeoutMS:   750,
				MaxMemoryMB: 64,
				Routes: []BackendRoute{
					{Method: "GET", Path: "/stats", Auth: "public"},
					{Method: "POST", Path: "/admin", Auth: "admin"},
				},
			},
		},
	}
	manifest, err := backendManifest(theme, "theme.aurora-2")
	require.NoError(t, err)
	require.Equal(t, "theme.aurora-2", manifest.ID)
	require.Equal(t, "1.2.3", manifest.Version)
	require.Equal(t, "assets/go/theme.wasm", manifest.Backend.Entry)
	require.Equal(t, 750, manifest.Backend.TimeoutMS)
	require.Len(t, manifest.Backend.Routes, 2)
	require.Contains(t, manifest.Permissions, "http.route.public")
	require.Contains(t, manifest.Permissions, "admin.route")

	require.Equal(t, "theme.aurora_2", virtualPluginID("Aurora_2"))
	require.Equal(t, "theme.aurora", virtualPluginID("aurora"))
}

func TestBackendManifestWithoutBackend(t *testing.T) {
	_, err := backendManifest(InstalledTheme{Manifest: Manifest{ID: "aurora"}}, "theme.aurora")
	require.Error(t, err)
}
