package vuka

import "testing"

// A range over a path holding a list is the index loop it always was; one
// with no variable counts its items; a path holding a number counts.
func TestRangeOverIntegersAndLists(t *testing.T) {
	for src, want := range map[string]string{
		"for i := range Names {\n<b>{i}</b>\n}":   "<b>0</b><b>1</b><b>2</b>",
		"for range Names {\n<u>-</u>\n}":          "<u>-</u><u>-</u><u>-</u>",
		"for i := range N - 4 {\n<b>{i}</b>\n}":   "<b>0</b><b>1</b><b>2</b>",
		"for i := range len(Names) + 1 {\n{i}\n}": "0123",
	} {
		if got := exprBody(t, src); got != want {
			t.Errorf("%s: got %s want %s", src, got, want)
		}
	}
}
