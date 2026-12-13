package cache

import (
	"math"
	"testing"
)

func TestEncodeFloat32Vector(t *testing.T) {
	vec := []float32{1.0, -0.5}
	encoded := encodeFloat32Vector(vec)
	if len(encoded) != 8 {
		t.Fatalf("expected 8 bytes, got %d", len(encoded))
	}
	b0 := math.Float32bits(1.0)
	if encoded[0] != byte(b0) || encoded[3] != byte(b0>>24) {
		t.Fatalf("unexpected little-endian encoding for 1.0: %v", encoded[:4])
	}
}

func TestEscapeTag(t *testing.T) {
	got := escapeTag("meta-llama/llama-3.1-8b-instant")
	want := `meta\-llama\/llama\-3\.1\-8b\-instant`
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestParseSearchResultRESP2AndRESP3(t *testing.T) {
	sc := NewSemanticCache(nil, 0.95, 60)

	resp2 := []any{
		int64(1),
		"cache:default:1",
		[]any{"response", `{"ok":true}`, "score", "0.02"},
	}
	res2, err := sc.parseSearchResult(resp2)
	if err != nil || !res2.Hit || res2.Response != `{"ok":true}` {
		t.Fatalf("expected RESP2 hit, got %+v err=%v", res2, err)
	}

	resp3 := map[any]any{
		"results": []any{
			map[any]any{
				"extra_attributes": map[any]any{
					"response": `{"ok":true}`,
					"score":    "0.03",
				},
			},
		},
	}
	res3, err := sc.parseSearchResult(resp3)
	if err != nil || !res3.Hit || res3.Response != `{"ok":true}` {
		t.Fatalf("expected RESP3 hit, got %+v err=%v", res3, err)
	}

	miss := map[any]any{
		"results": []any{
			map[any]any{
				"extra_attributes": map[any]any{
					"response": `{"ok":true}`,
					"score":    "0.20",
				},
			},
		},
	}
	resMiss, err := sc.parseSearchResult(miss)
	if err != nil || resMiss.Hit {
		t.Fatalf("expected miss for similarity 0.80, got %+v err=%v", resMiss, err)
	}
}
