package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func bannerFixture(t *testing.T, raw string) BannerData {
	t.Helper()
	total, rows, err := parseBannerPage([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return BannerData{total, rows}
}

func TestBannerOrderingAndRankAreIgnored(t *testing.T) {
	a := bannerFixture(t, `{"code":0,"total":2,"data":[{"id":"a","title":"Banner","type":"vertical","drama_num":2,"drama_alg":[{"int_id":1,"title":"One","cn_title":"一"},{"int_id":2,"title":"Two","cn_title":"二"}]},{"id":"r","type":"rank","drama_alg":"invalid ignored"}]}`)
	b := bannerFixture(t, `{"code":0,"total":2,"data":[{"id":"r","type":"rank","title":"rank changed"},{"id":"a","title":"Banner","type":"vertical","drama_num":2,"drama_alg":[{"int_id":"2","title":"Two","cn_title":"二"},{"int_id":"1","title":"One","cn_title":"一"}]}]}`)
	if got := compareBannerData(a, b); got.Status != "unchanged" {
		t.Fatalf("ordering/rank reported as change: %+v", got)
	}
	counts := bannerCounts(a)
	if counts.Total != 2 || counts.Rank != 1 || counts.Associations != 2 || counts.UniqueDramas != 2 {
		t.Fatalf("counts %+v", counts)
	}
	b.Placements[1].Dramas[0].CNTitle = "修改"
	if got := compareBannerData(a, b); got.Status != "changed" || len(got.Modified) != 1 {
		t.Fatalf("real change lost: %+v", got)
	}
}

func TestBannerLabelChangeIsRetained(t *testing.T) {
	a := bannerFixture(t, `{"code":0,"total":1,"data":[{"id":"a","type":"vertical","title":"x","drama_alg":[]}]}`)
	b := bannerFixture(t, `{"code":0,"total":1,"data":[{"id":"a","type":"vertical","title":"x","label":"new","drama_alg":[]}]}`)
	if bannerFingerprint(a) == bannerFingerprint(b) {
		t.Fatal("label change was not retained")
	}
	b.Placements[0].Label = nil
	b.Placements[0].Dramas = []BannerDrama{{IntID: "1"}, {IntID: "1"}}
	if bannerFingerprint(a) == bannerFingerprint(b) {
		t.Fatal("duplicate membership lost")
	}
}

func TestBannerRejectsMalformedResponses(t *testing.T) {
	for _, raw := range []string{`{}`, `{"code":1,"total":0,"data":[]}`, `{"code":0,"total":0,"data":null}`, `{"code":0,"total":1,"data":[{"id":"a","title":"x","type":"vertical"}]}`, `{"code":0,"total":1,"data":[{"id":"a","title":"x","type":"vertical","drama_alg":[{"int_id":1.2}]}]}`} {
		if _, _, err := parseBannerPage([]byte(raw)); err == nil {
			t.Fatalf("accepted invalid response %s", raw)
		}
	}
}

func TestBannerPaginationAndLanguageIsolation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("lang") != "zh-TW" || !strings.Contains(r.Header.Get("Cookie"), "x-token=secret") {
			t.Error("missing language/auth")
		}
		if r.URL.Query().Get("page") == "1" {
			w.Write([]byte(`{"code":0,"total":2,"data":[{"id":"a","type":"rank"}]}`))
		} else {
			w.Write([]byte(`{"code":0,"total":2,"data":[{"id":"b","type":"rank"}]}`))
		}
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	data, err := fetchBannerData(context.Background(), server.Client(), base, "secret", "zh-TW")
	if err != nil || len(data.Placements) != 2 {
		t.Fatalf("pagination: %+v %v", data, err)
	}
}

func TestBannerRepeatedPageCannotBeSavedAsSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":0,"total":2,"data":[{"id":"a","type":"rank"}]}`))
	}))
	defer server.Close()
	base, _ := url.Parse(server.URL)
	if _, err := fetchBannerData(context.Background(), server.Client(), base, "x", "en"); err == nil {
		t.Fatal("accepted repeated pages")
	}
}

func TestBannerSignedDramaNumIsPreserved(t *testing.T) {
	data := bannerFixture(t, `{"code":0,"total":1,"data":[{"id":"a","type":"vertical","title":"x","drama_num":-1,"drama_alg":[]}]}`)
	if data.Placements[0].DramaNum == nil || *data.Placements[0].DramaNum != -1 {
		t.Fatal("upstream signed config lost")
	}
	if bannerCounts(data).ConfiguredDramas != 0 {
		t.Fatal("negative sentinel must not reduce counts")
	}
}

func TestBannerFeishuHTTPFailureAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer server.Close()
	var result any
	if err := bannerFeishuPOST(context.Background(), server.Client(), server.URL, "", map[string]string{}, &result); err == nil {
		t.Fatal("accepted failed delivery")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := bannerFeishuPOST(ctx, server.Client(), server.URL, "", map[string]string{}, &result); err == nil {
		t.Fatal("ignored cancellation")
	}
}

// Opt-in read-only live verification; never accesses production in normal tests.
func TestBannerStoredBaseline(t *testing.T) {
	runID := os.Getenv("BANNER_VERIFY_RUN_ID")
	if runID == "" {
		t.Skip("set BANNER_VERIFY_RUN_ID for read-only snapshot verification")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, _, err := DatabaseManager.DB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT lang,status,payload,fingerprint FROM drama_banner_snapshots WHERE run_id=?`, runID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	total, associations, ranks := 0, 0, 0
	for rows.Next() {
		var lang, status, payload, fingerprint string
		if err = rows.Scan(&lang, &status, &payload, &fingerprint); err != nil {
			t.Fatal(err)
		}
		if seen[lang] || status != "success" {
			t.Fatalf("duplicate/unsuccessful %s %s", lang, status)
		}
		seen[lang] = true
		var data BannerData
		if err = json.Unmarshal([]byte(payload), &data); err != nil {
			t.Fatal(err)
		}
		if bannerFingerprint(data) != fingerprint {
			t.Fatal("stored data fingerprint mismatch")
		}
		for _, b := range data.Placements {
			if b.Rank && (b.Title != "" || len(b.Dramas) > 0) {
				t.Fatal("rank details should be skipped")
			}
			if lang == "ms" && b.DramaNum != nil {
				t.Logf("ms drama_num=%d", *b.DramaNum)
			}
		}
		c := bannerCounts(data)
		total += c.Total
		associations += c.Associations
		ranks += c.Rank
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, lang := range bannerSnapshotLanguages {
		if !seen[lang] {
			t.Fatalf("missing language %s", lang)
		}
	}
	t.Logf("verified %d languages, %d placements, %d rank markers, %d drama associations", len(seen), total, ranks, associations)
}
