package source

import (
	"reflect"
	"testing"
)

func TestBundledSourceAndSQLStrings(t *testing.T) {
	data, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	const checksum = "1fcfb1793e4c0d0564f70bba9a99ebe67461c7619af5d4763cf2383867036462"
	if len(data.Components) != 398 || len(data.CVEs) != 1000 || data.Checksum != checksum {
		t.Fatalf("bundled source counts/checksum = %d/%d/%s", len(data.Components), len(data.CVEs), data.Checksum)
	}
	candidates, multiComponentCVEs := 0, 0
	for _, cve := range data.CVEs {
		count := len(Match(cve, data.Components))
		candidates += count
		if count > 1 {
			multiComponentCVEs++
		}
	}
	if multiComponentCVEs != 295 {
		t.Fatalf("CVEs with multiple candidate components = %d, want 295", multiComponentCVEs)
	}
	if candidates != 3576 || data.CVEs[0].CVEID != "CVE-2026-9999" || data.Components[0].PURL != "pkg:7-zip/7-zip" {
		t.Fatalf("candidate count or source row order changed, got %d candidates", candidates)
	}
	rows, err := parseComponents(`INSERT INTO tmp_comp VALUES
		('pkg:npm/acme/demo@1.0.0','cpe:2.3:a:acme:demo','npm','acme','demo','1.0.0',NULL,'A comma, then \'quoted\' text\nnext',NULL,NULL,'JavaScript',NULL),
		('pkg:a/two','cpe:two','npm','a','two','1',NULL,'vendor''s note (with comma, too)',NULL,NULL,NULL,NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || text(rows[0].Description) != "A comma, then 'quoted' text\nnext" ||
		text(rows[1].Description) != "vendor's note (with comma, too)" {
		t.Fatalf("decoded fields changed, got %+v", rows)
	}
	if _, err := parseComponents("INSERT INTO tmp_comp VALUES ('pkg:a/one')"); err == nil {
		t.Fatal("accepted a source row with missing columns")
	}
	if got := ArrayJSON([]byte(`["v1",2,true,null,[1,null],{}]`)); !reflect.DeepEqual(got, []string{"v1", "2", "true", "null", "1,", "[object Object]"}) {
		t.Fatalf("legacy array coercion changed: %q", got)
	}
}
