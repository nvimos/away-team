package main

import (
	"strings"
	"testing"
)

func TestConvert(t *testing.T) {
	t.Parallel()
	in := `{"type":"step_start","part":{"type":"step-start"}}
{"type":"text","part":{"text":"pong"}}
{"type":"tool_use","part":{"tool":"bash","state":{"status":"completed","title":"shell","input":{"command":"go test"},"output":"ok\nagent usage: in=9 out=9\n"}}}
{"type":"step_finish","part":{"cost":0.25,"tokens":{"input":100,"output":4,"reasoning":16,"cache":{"read":50,"write":0}}}}
{"type":"step_finish","part":{"cost":0.5,"tokens":{"input":10,"output":1,"reasoning":0,"cache":{"read":0,"write":0}}}}
{"type":"error","error":"quota"}
not json`
	want := `pong
[bash] completed go test
  ok
  agent usage: in=9 out=9
{"type":"error","error":"quota"}
not json
agent usage: in=160 out=21 cost=0.7500
`
	var out strings.Builder
	if err := convert(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}
