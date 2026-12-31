package playerjs

import (
	"strings"
	"testing"
)

// sample has the structure of the real player: hoisted names, a method alias, a shadowed name and browser access.
const sample = `var _yt_player={};(function(g){var window=this;/* note */
var z="reverse;join;n".split(";"),unused=(function(){return "drop me"})(),a=(5>>>0),later;
function helper(t){return t.split("")[z[0]]()[z[1]]("")}
later=document.createElement("div");
g.Address=function(u){this.q={n:u.split("n=")[1]}};
g.k=g.Address.prototype;
g.k.set=function(k,v){this.q[k]=v};
g.k.get=function(k){return this.q[k]};
g.k.finish=function(){let a=this.q;a.n=helper(a.n)+suffix};
g.k=g.Other.prototype;g.k.other=function(){return unused};
var suffix=(a+"x"),config={signatureTimestamp:20810};
var build=function(url,name="",value=""){url=new g.Address(url,!0);url.set("alr","yes");return url};
})(_yt_player);`

// TestExtract checks that the script solves a value and leaves out what it does not use.
func TestExtract(t *testing.T) {
	script, timestamp, err := Extract(sample)
	if err != nil {
		t.Fatal(err)
	}
	if timestamp != "20810" {
		t.Errorf("timestamp = %q", timestamp)
	}
	for _, text := range []string{"drop me", "createElement", "other"} {
		if strings.Contains(script, text) {
			t.Errorf("script contains %q", text)
		}
	}
	p := &player{ID: "sample", Script: script}
	if err := p.start(); err != nil {
		t.Fatalf("%v\n%s", err, script)
	}
	if got, err := p.solve("abc"); got != "cba5x" || err != nil {
		t.Errorf("solve = %q, %v", got, err)
	}
}

// TestExtractInvalid checks players without the expected function.
func TestExtractInvalid(t *testing.T) {
	for _, source := range []string{"", "syntax error(", "(function(g){var a=1})({})"} {
		if _, _, err := Extract(source); err == nil {
			t.Errorf("Extract(%q) returned no error", source)
		}
	}
}
