package pii

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// benchSpan names an expected match by its literal value rather than a
// hand-counted byte offset (UTF-8 offsets into Chinese text are easy to get
// wrong by hand); loadBenchCases resolves it to a Match by searching text
// left to right. Spans within one case must be listed in the order they
// appear in text.
type benchSpan struct {
	Type  EntityType `json:"type"`
	Value string     `json:"value"`
}

type benchCase struct {
	ID    string      `json:"id"`
	Text  string      `json:"text"`
	Spans []benchSpan `json:"spans"`
}

type resolvedCase struct {
	id    string
	text  string
	spans []Match
}

func loadBenchCases(t *testing.T) []resolvedCase {
	t.Helper()
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	var cases []benchCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("parse testdata: %v", err)
	}

	resolved := make([]resolvedCase, 0, len(cases))
	for _, c := range cases {
		rc := resolvedCase{id: c.ID, text: c.Text}
		searchFrom := 0
		for _, sp := range c.Spans {
			idx := strings.Index(c.Text[searchFrom:], sp.Value)
			if idx < 0 {
				t.Fatalf("case %s: span value %q not found in text at/after byte %d", c.ID, sp.Value, searchFrom)
			}
			start := searchFrom + idx
			end := start + len(sp.Value)
			rc.spans = append(rc.spans, Match{Type: sp.Type, Value: sp.Value, Start: start, End: end})
			searchFrom = end
		}
		resolved = append(resolved, rc)
	}
	return resolved
}

type score struct{ tp, fp, fn int }

func (s score) precision() float64 {
	if s.tp+s.fp == 0 {
		return 1
	}
	return float64(s.tp) / float64(s.tp+s.fp)
}

func (s score) recall() float64 {
	if s.tp+s.fn == 0 {
		return 1
	}
	return float64(s.tp) / float64(s.tp+s.fn)
}

func (s score) f1() float64 {
	p, r := s.precision(), s.recall()
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}

// minF1 is the per-type floor this package is held to on its own curated
// corpus (testdata/cases.json). A drop below this means a change regressed
// either recall (missed PII) or precision (flagged ordinary text) — fix the
// detector, don't lower the number. Types with an inherently weak shape
// (CN passport: one letter + 8 digits; AWS secret key: no fixed prefix) get
// a lower floor because no regex closes that gap; the comment next to each
// says why.
//
// TypeSecretOpenAIKey and TypeSecretHuggingFace are intentionally absent:
// their regex is copied verbatim from each provider's own documented key
// shape, so a fixture that actually matches is byte-for-byte what a real
// leaked key looks like — which is also exactly what GitHub's push
// protection flags on the raw file. Rather than engineer around that, this
// corpus only carries negative cases for those two (see
// secret-openai-no-marker-1, secret-huggingface-too-short-1); their
// positive-match behavior was checked locally during development and isn't
// covered by CI.
var minF1 = map[EntityType]float64{
	TypeEmail:                0.95,
	TypePhoneCN:              0.9,
	TypePhoneIntl:            0.85,
	TypeCreditCard:           0.85,
	TypeCNResidentID:         0.9,
	TypeCNPassport:           0.5, // single letter + 8 digits collides with order/invoice numbers
	TypeUSSSN:                0.9,
	TypeIPAddress:            0.9,
	TypeSecretAWSAccessKey:   0.95,
	TypeSecretAWSSecretKey:   0.5, // no fixed prefix; see detect_secret.go
	TypeSecretGitHubToken:    0.95,
	TypeSecretSlackToken:     0.9,
	TypeSecretGoogleAPIKey:   0.95,
	TypeSecretStripeKey:      0.95,
	TypeSecretAnthropicKey:   0.95,
	TypeSecretDeepSeekKey:    0.9,
	TypeSecretGLMKey:         0.9,
	TypeSecretKimiKey:        0.9,
	TypeSecretMiniMaxKey:     0.9,
	TypeSecretOpenRouterKey:  0.95,
	TypeSecretGroqKey:        0.95,
	TypeSecretXAIKey:         0.95,
	TypeSecretPerplexityKey:  0.95,
	TypeSecretReplicateToken: 0.95,
	TypeSecretFireworksKey:   0.9,
	TypeSecretMistralKey:     0.9,
	TypeSecretCohereKey:      0.9,
	TypeSecretJWT:            0.9,
	TypeSecretPrivateKey:     0.9,
}

func TestBenchAccuracy(t *testing.T) {
	cases := loadBenchCases(t)
	scores := make(map[EntityType]*score)
	get := func(typ EntityType) *score {
		s, ok := scores[typ]
		if !ok {
			s = &score{}
			scores[typ] = s
		}
		return s
	}

	for _, c := range cases {
		got := Detect(c.text)
		gotUsed := make([]bool, len(got))
		wantUsed := make([]bool, len(c.spans))

		for gi, g := range got {
			for wi, w := range c.spans {
				if wantUsed[wi] || gotUsed[gi] {
					continue
				}
				if g.Type == w.Type && g.Start == w.Start && g.End == w.End {
					gotUsed[gi] = true
					wantUsed[wi] = true
					get(w.Type).tp++
				}
			}
		}
		for gi, g := range got {
			if !gotUsed[gi] {
				get(g.Type).fp++
				t.Logf("case %s: unexpected %s match %q at [%d:%d]", c.id, g.Type, g.Value, g.Start, g.End)
			}
		}
		for wi, w := range c.spans {
			if !wantUsed[wi] {
				get(w.Type).fn++
				t.Logf("case %s: missed %s %q", c.id, w.Type, w.Value)
			}
		}
	}

	var typesInOrder []EntityType
	for typ := range minF1 {
		typesInOrder = append(typesInOrder, typ)
	}
	sortTypes(typesInOrder)

	for _, typ := range typesInOrder {
		want := minF1[typ]
		s := scores[typ]
		if s == nil {
			s = &score{}
		}
		f1 := s.f1()
		t.Logf("%-24s precision=%.2f recall=%.2f f1=%.2f (tp=%d fp=%d fn=%d)",
			typ, s.precision(), s.recall(), f1, s.tp, s.fp, s.fn)
		if f1 < want {
			t.Errorf("%s: f1=%.2f below floor %.2f", typ, f1, want)
		}
	}
}

func sortTypes(types []EntityType) {
	for i := 1; i < len(types); i++ {
		for j := i; j > 0 && types[j-1] > types[j]; j-- {
			types[j-1], types[j] = types[j], types[j-1]
		}
	}
}
