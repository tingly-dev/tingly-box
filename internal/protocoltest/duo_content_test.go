package protocoltest

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newContentTestEnv(t *testing.T, transform func([]byte) []byte) *DuoEnv {
	t.Helper()
	mock := newDuoUsageMock()
	t.Cleanup(mock.Close)
	upstream := httptest.NewServer(http.HandlerFunc(mock.chat))
	t.Cleanup(upstream.Close)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := httptest.NewRecorder()
		mock.messages(recorder, r)
		raw := recorder.Body.Bytes()
		if transform != nil {
			raw = transform(raw)
		}
		for k, values := range recorder.Header() {
			for _, v := range values {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(raw)
	}))
	t.Cleanup(gateway.Close)
	return &DuoEnv{TB1: &DuoInstance{BaseURL: upstream.URL}, TB2: &DuoInstance{BaseURL: gateway.URL}, client: gateway.Client(), web: &duoWebFixture{}}
}

func TestDuoContentConsistency(t *testing.T) {
	for _, tc := range []struct {
		name        string
		replacement string
		pass        bool
	}{
		{"unchanged", duoUsageMockText, true},
		{"different-nonempty-text", "different reply", false},
		{"duplicated-text", duoUsageMockText + duoUsageMockText, false},
		{"missing-last-byte", duoUsageMockText[:len(duoUsageMockText)-1], false},
		{"extra-whitespace", duoUsageMockText + " ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newContentTestEnv(t, func(raw []byte) []byte {
				return bytes.ReplaceAll(raw, []byte(duoUsageMockText), []byte(tc.replacement))
			})
			route := DuoDefaultRoute
			count := 0
			for _, check := range env.RunFunctionalChecks(route, 1024) {
				if strings.HasSuffix(check.Name, "/content_consistency") {
					count++
					if check.Pass != tc.pass {
						t.Fatalf("%s: got pass=%t; %s", check.Name, check.Pass, check.Detail)
					}
				} else if !check.Pass {
					t.Fatalf("unexpected structural failure: %s %s", check.Name, check.Detail)
				}
			}
			if count != 2 {
				t.Fatal("missing stream/nonstream comparisons", count)
			}
			if _, err := env.DrainStreaming(route, BuildConversationBody(route, 1024, true), 0); (err == nil) != tc.pass {
				t.Fatalf("memory drain consistency: %v", err)
			}
			report, err := env.RunTrioLoad(route, 1024, 2, 2, 1, 0)
			if err != nil {
				t.Fatal(err)
			}
			expectedFailures := 4
			if tc.pass {
				expectedFailures = 0
			}
			if report.Failures != expectedFailures {
				t.Fatalf("load accepted corrupted text: %+v", report)
			}
		})
	}
}

func TestDuoContentComparisonPreservesText(t *testing.T) {
	expected := " \n中文 café e\u0301"
	assertion := duoContentAssertion(expected)
	if err := assertion.Check(&RoundTripResult{Content: expected}); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []string{strings.TrimSpace(expected), strings.ReplaceAll(expected, "中文", "文中"), strings.ReplaceAll(expected, "e\u0301", "é")} {
		if err := assertion.Check(&RoundTripResult{Content: changed}); err == nil {
			t.Fatalf("accepted modified text %q", changed)
		}
	}
	large := strings.Repeat("x", 1024*1024)
	if err := duoContentAssertion(large).Check(&RoundTripResult{Content: large + "y"}); err == nil || len(err.Error()) > 256 {
		t.Fatal("missing or unbounded mismatch diagnostic", err)
	}
}

func TestDuoContentBaselineFailure(t *testing.T) {
	env := newContentTestEnv(t, nil)
	unavailable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer unavailable.Close()
	env.TB1.BaseURL = unavailable.URL
	route := DuoDefaultRoute
	checks := env.RunFunctionalChecks(route, 1024)
	if len(checks) != 2 {
		t.Fatalf("expected two failed baseline checks: %+v", checks)
	}
	for _, check := range checks {
		if check.Pass || !strings.HasSuffix(check.Name, "/upstream-baseline") {
			t.Fatalf("baseline failure hidden: %+v", check)
		}
	}
	if _, err := env.DrainStreaming(route, BuildConversationBody(route, 1024, true), 0); err == nil {
		t.Fatal("memory load ignored missing baseline")
	}
	if _, err := env.RunTrioLoad(route, 1024, 1, 1, 1, 0); err == nil {
		t.Fatal("concurrent load ignored missing baseline")
	}
}
