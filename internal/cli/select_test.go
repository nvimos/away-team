package cli

import (
	"reflect"
	"testing"
)

func TestParseSelection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		want    []int
		wantErr bool
	}{
		{"single", "3", []int{3}, false},
		{"spaces", "1 2 3 4", []int{1, 2, 3, 4}, false},
		{"commas", "1,2,3,4", []int{1, 2, 3, 4}, false},
		{"range", "1-4", []int{1, 2, 3, 4}, false},
		{"mixed spec example", "2,3 10-20 40 50", append([]int{2, 3}, append(rangeInts(10, 20), 40, 50)...), false},
		{"reversed range normalized", "20-10", rangeInts(10, 20), false},
		{"comma+space mix", "1, 3 5,7", []int{1, 3, 5, 7}, false},
		{"duplicates collapse", "2 2,2 2", []int{2}, false},
		{"sorted output", "5 1 3", []int{1, 3, 5}, false},
		{"zero is invalid", "0", nil, true},
		{"range with zero", "0-3", nil, true},
		{"garbage", "abc", nil, true},
		{"trailing dash", "3-", nil, true},
		{"negative", "-3", nil, true},
		{"empty", "", nil, false}, // empty selection cancels nothing
		{"newline terminated", "4\n", []int{4}, false},
		{"CRLF terminated", "4\r\n", []int{4}, false},
		{"newline as separator", "1 2\n3", []int{1, 2, 3}, false},
		{"trailing spaces and CRLF", "1-2, 3 \r\n", []int{1, 2, 3}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseSelection(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseSelection(%q) = %v, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSelection(%q): %v", tc.in, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ParseSelection(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func rangeInts(lo, hi int) []int {
	var out []int
	for i := lo; i <= hi; i++ {
		out = append(out, i)
	}
	return out
}
