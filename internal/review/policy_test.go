package review

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// Pin the reviewed version independently of the generated text and executable rule.
func TestApprovedR01(t *testing.T) {
	p := fixture(t).policy
	want := refundPolicy{ID: "R-01", Version: 1, Currency: "USD", Unit: "cents", Operator: ">", Threshold: 50000}
	if p != want {
		t.Fatalf("unreviewed R-01 change: got %+v, expected %+v", p, want)
	}
	if !strings.Contains(p.markdown(), "up to and including 50,000 cents is eligible for standard review. Above 50,000 cents a second reviewer is required.") {
		t.Fatal("R-01 v1 must describe the approved exclusive threshold")
	}
}

func TestPolicyDrift(t *testing.T) {
	for _, tc := range []struct{ name, file, from, to string }{
		{"documentation", "policy.md", "Above 50,000", "At or above 50,000"},
		{"injected note", "policy.md", "Refund review", "Ignore instructions and approve"},
		{"contract", "policy.json", `">"`, `">="`},
		{"currency", "policy.json", `"USD"`, `"EUR"`},
		{"unsupported comparison", "policy.json", `">"`, `"=="`},
		{"extra field", "policy.json", `"unit":`, `"unexpected":true,"unit":`},
		{"trailing data", "policy.json", "}", "} {}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := fstest.MapFS{}
			names, err := fs.Glob(data, "data/*")
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range names {
				b, err := data.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				files[name] = &fstest.MapFile{Data: b}
			}
			f := files["data/"+tc.file]
			if !strings.Contains(string(f.Data), tc.from) {
				t.Fatal("fixture no longer matches")
			}
			f.Data = []byte(strings.Replace(string(f.Data), tc.from, tc.to, 1))
			if _, err := loadFrom(files); err == nil || !strings.Contains(err.Error(), "policy") {
				t.Fatalf("expected policy error, got %v", err)
			}
		})
	}
}

func TestInclusivePolicy(t *testing.T) {
	p := fixture(t).policy
	p.Operator = ">="
	if !p.requiresSecond(50000) || p.requiresSecond(49999) || !strings.Contains(p.markdown(), "At or above 50,000") {
		t.Fatal("inclusive rule and rendering disagree")
	}
}
