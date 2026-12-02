package transpile_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile/hostir"
)

// TestHostIRBindRoundTrip: element reads and bindvalue nodes decode to
// what was encoded, and a malformed one is refused.
func TestHostIRBindRoundTrip(t *testing.T) {
	tree := &hostir.Tree{
		S: []string{"<input", "><button", ">go</button>"},
		D: []hostir.Node{
			&hostir.BindValue{Field: "q", Pace: &hostir.Pace{Kind: "debounce", Ms: 250}},
			&hostir.Send{Event: "Go", On: "click", Args: []hostir.Operand{
				hostir.ElOf(hostir.ReadValue), hostir.ElOf(hostir.ReadChecked), hostir.ElOf(hostir.ReadAttr("data-id")), hostir.PathOf("n"),
			}},
		},
	}
	b, err := hostir.Marshal(tree, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`{"t":"bindvalue","field":"q","pace":{"kind":"debounce","ms":250}}`,
		`[{"el":"value"},{"el":"checked"},{"el":{"attr":"data-id"}},{"p":["n"]}]`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the document lacks %s:\n%s", want, b)
		}
	}
	var back hostir.Tree
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&back, tree) {
		t.Errorf("decoded differs:\n%#v", back)
	}
	for _, bad := range []string{
		`{"s":["",""],"d":[{"t":"bindvalue","field":"","pace":null}]}`,
		`{"s":["",""],"d":[{"t":"bindvalue","field":"q","pace":{"kind":"later","ms":1}}]}`,
		`{"s":["",""],"d":[{"t":"send","event":"Go","on":"click","args":[{"el":"text"}]}]}`,
		`{"s":["",""],"d":[{"t":"send","event":"Go","on":"click","args":[{"el":{"attr":""}}]}]}`,
	} {
		var x hostir.Tree
		if err := json.Unmarshal([]byte(bad), &x); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}
