package services

import (
	"github.com/gin-gonic/gin"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBannerReportLazyDataAndLegacy(t *testing.T) {
	root, id, _ := dramaReportFixture(t, 2)
	router := dramaReportTestRouter(root)
	router.GET("/api/test-runs/:runId/banner-data", func(c *gin.Context) { serveDramaBannerReport(c, root) })
	router.GET("/api/test-runs/:runId/banner-script.js", GetDramaBannerScriptHandler)
	url := "/api/test-runs/" + id
	old := dramaReportRequest(router, url+"/banner-data")
	if old.Code != 200 || !strings.Contains(old.Body.String(), `"available":false`) {
		t.Fatalf("legacy status %d %s", old.Code, old.Body.String())
	}
	data := BannerData{Total: 1, Placements: []BannerPlacement{{ID: "one", Title: "PLACEMENT_SECRET", Type: "vertical", Dramas: []BannerDrama{{IntID: "123", Title: "DRAMA_SECRET<script>alert(1)</script>"}}}}}
	result := BannerRunResult{Day: "2026-11-16", Environment: "prod", Languages: []BannerLanguageResult{{Language: "en", Data: &data, Counts: bannerCounts(data), Comparison: BannerComparison{Status: "no_baseline"}}}}
	target := filepath.Join(testRunStorageRoot(root), id, "artifacts", "banner_snapshot.json")
	if err := writeDramaJSON(target, result); err != nil {
		t.Fatal(err)
	}
	summary := dramaReportRequest(router, url+"/banner-data")
	if summary.Code != 200 || strings.Contains(summary.Body.String(), "PLACEMENT_SECRET") || strings.Contains(summary.Body.String(), "DRAMA_SECRET") {
		t.Fatalf("summary leaked full details: %s", summary.Body.String())
	}
	detail := dramaReportRequest(router, url+"/banner-data?lang=en")
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), "DRAMA_SECRET") || strings.Contains(detail.Body.String(), "<script>") {
		t.Fatalf("missing/unsafe detail: %s", detail.Body.String())
	}
	if bad := dramaReportRequest(router, url+"/banner-data?lang=ru"); bad.Code != 400 {
		t.Fatal("unknown language accepted")
	}
	page := dramaReportRequest(router, url+"/artifacts/report")
	if !strings.Contains(page.Body.String(), `id="banner-panel"`) || !strings.Contains(page.Body.String(), "/banner-script.js") {
		t.Fatal("missing banner module")
	}
	errors := dramaReportRequest(router, url+"/errors")
	if strings.Contains(errors.Body.String(), `id="banner-panel"`) {
		t.Fatal("banner module leaked into errors-only page")
	}
	script := dramaReportRequest(router, url+"/banner-script.js")
	if script.Code != 200 || !strings.Contains(script.Header().Get("Content-Type"), "javascript") {
		t.Fatal("script route unavailable")
	}
	if err := os.WriteFile(target, []byte(`{invalid`), 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := dramaReportRequest(router, url+"/banner-data")
	if corrupt.Code != 500 {
		t.Fatal("corrupt file treated as no changes")
	}
}
