package ai

import (
	"errors"
	"math"
	"testing"
)

func TestParseOutput(t *testing.T) {
	var o Output
	raw := "Sure!\n```json\n{\"caption\":\"a girl\",\"emotions\":[\"smug\"],\"keywords\":[\"grin\"]}\n```"
	if err := ParseOutput(raw, &o); err != nil || o.Caption != "a girl" {
		t.Fatalf("%v %+v", err, o)
	}
	if err := ParseOutput("no json here", &o); err == nil {
		t.Fatal("want error")
	}
}

func TestNormalize(t *testing.T) {
	v := Normalize([]float64{3, 4, 12}, 2)
	if len(v) != 2 || math.Abs(float64(v[0])-0.6) > 1e-6 || math.Abs(float64(v[1])-0.8) > 1e-6 {
		t.Fatalf("got %v", v)
	}
}

func TestRecommend(t *testing.T) {
	cases := []struct {
		hw   Hardware
		want string
	}{
		{Hardware{GPU: "NVIDIA GeForce RTX 3090", VRAMGB: 24}, "google/gemma-4-26b-a4b"},
		{Hardware{VRAMGB: 12}, "google/gemma-4-12b"},
		{Hardware{VRAMGB: 8}, "google/gemma-4-e4b"},
		{Hardware{RAMGB: 32}, "google/gemma-4-e2b"},
		{Hardware{RAMGB: 36, Unified: true}, "google/gemma-4-26b-a4b"},
	}
	for _, c := range cases {
		if got := Recommend(c.hw).Key; got != c.want {
			t.Errorf("%v: got %s want %s", c.hw, got, c.want)
		}
	}
}

func TestSchemaHasEmotionEnum(t *testing.T) {
	s := Schema([]string{"smug", "sad"})
	props := s["properties"].(map[string]any)
	items := props["emotions"].(map[string]any)["items"].(map[string]any)
	if len(items["enum"].([]string)) != 2 {
		t.Fatal("enum missing")
	}
}

func TestSameModel(t *testing.T) {
	if !sameModel("google/gemma-4-26b-a4b", "gemma-4-26b-a4b@q4_k_m") || sameModel("google/gemma-4-31b", "google/gemma-4-e2b") {
		t.Fatal("sameModel wrong")
	}
}

func errorsAs(err error, target any) bool { return errors.As(err, target) }
