package usage

import "testing"

func TestParse(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]*Usage{
		"agent usage: in=100 out=20 cost=0.5": {100, 20, 0.5},
		"agent usage: in=100 out=20\r":        {100, 20, 0},
		"the agent usage: in=1 out=2":         nil,
		"agent usage: in=1":                   nil,
		"  agent usage: in=1 out=2":           nil,
		"agent usage: in=1 out=2 cost=free":   nil,
	} {
		got, ok := Parse(line)
		if ok != (want != nil) || ok && got != *want {
			t.Errorf("Parse(%q) = %+v, %v", line, got, ok)
		}
	}
	u := Usage{100, 20, 0.5}
	if got, ok := Parse(u.String()); !ok || got != u {
		t.Errorf("round trip: %+v, %v", got, ok)
	}
}

func TestAdd(t *testing.T) {
	t.Parallel()
	a := &Usage{1, 2, 0.25}
	if got := *Add(a, a); got != (Usage{2, 4, 0.5}) {
		t.Errorf("sum %+v", got)
	}
	if Add(nil, a) != a || Add(a, nil) != a || Add(nil, nil) != nil {
		t.Error("nil must add nothing")
	}
}
