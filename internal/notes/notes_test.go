package notes

import (
	"strings"
	"testing"
)

func TestSplitTN(t *testing.T) {
	d, tn := Split(`I said "Stop, stop right there."<tn>This is a currently viral meme about Ma Baoguo.</tn>`)
	if d != `I said "Stop, stop right there."` {
		t.Fatalf("dialogue = %q", d)
	}
	if tn != "This is a currently viral meme about Ma Baoguo." {
		t.Fatalf("tn = %q", tn)
	}
}

func TestSplitOnlyTN(t *testing.T) {
	d, tn := Split(`<tn>Context only</tn>`)
	if d != "" || tn != "Context only" {
		t.Fatalf("got %q / %q", d, tn)
	}
}

func TestSplitPrefix(t *testing.T) {
	d, tn := Split("Young man, you don't respect martial ethics.<br>TL note: a famous line")
	if d != "Young man, you don't respect martial ethics." {
		t.Fatalf("dialogue = %q", d)
	}
	if tn != "a famous line" {
		t.Fatalf("tn = %q", tn)
	}
}

func TestSanitize(t *testing.T) {
	out := SanitizeHTML(`<b>hi</b><script>alert(1)</script><tn>note</tn><span onclick="x">y</span>`)
	if strings.Contains(out, "script") || strings.Contains(out, "onclick") {
		t.Fatalf("unsafe: %s", out)
	}
	if !strings.Contains(out, `<span class="tn">note</span>`) {
		t.Fatalf("tn not kept: %s", out)
	}
}

// Real note bodies from Danbooru post 4211218 (shortened).
func TestSplitRealNotes(t *testing.T) {
	d, tn := Split("I said \"Stop, stop right there.\"\n\n<tn>\nThis is a currently viral meme about the so-called Taichi master Ma Baoguo and his <s>heart-throbbing training center adventure</s> unexpected training center encounter.\nMa is a self-proclaimed Taichi master.</tn>")
	if d != `I said "Stop, stop right there."` {
		t.Fatalf("dialogue = %q", d)
	}
	if !strings.HasPrefix(tn, "This is a currently viral meme") || !strings.Contains(tn, "\nMa is a self-proclaimed") {
		t.Fatalf("tn = %q", tn)
	}
	d, tn = Split("<small>This line here is taken directly from the training center encounter video.\nCheck full transcript below.</small>\n<tn>\n<b>*Shaky camera*</b>\nHello, friends.</tn>")
	if d != "" {
		t.Fatalf("explanation leaked into dialogue: %q", d)
	}
	if !strings.HasPrefix(tn, "This line here is taken directly") || !strings.Contains(tn, "Hello, friends.") {
		t.Fatalf("tn = %q", tn)
	}
}
