package vuka

import (
	"strings"
	"testing"
)

type TfOrder struct{ Number string }

const gridMarkup = "for _, r := range Rows {\n<li>{Row(r)}</li>\n}"

func TestGenericComponentSeveralInstantiations(t *testing.T) {
	body, err := tfBody(t, `<components.TfGrid[TfTask] rows={[]TfTask{{Title: "t"}}} row={func(r TfTask) { <i>{r.Title}</i> }}/><components.TfGrid[TfOrder] rows={[]TfOrder{{Number: "o"}}} row={func(r TfOrder) { <b>{r.Number}</b> }}/>`,
		map[string]string{"tf-grid": gridMarkup}, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<li><i>t</i></li><li><b>o</b></li>") {
		t.Fatal(body)
	}
}

func TestGenericComponentTypeArgumentsQualified(t *testing.T) {
	body, err := tfBody(t, `<components.TfGrid[vuka.TfTask] rows={[]TfTask{{Title: "q"}}} row={func(r TfTask) { <i>{r.Title}</i> }}></components.TfGrid[vuka.TfTask]>`,
		map[string]string{"tf-grid": gridMarkup}, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<li><i>q</i></li>") {
		t.Fatal(body)
	}
}

func TestGenericComponentSeveralNeedTypeArguments(t *testing.T) {
	for _, c := range []struct{ tag, want string }{
		{`<components.TfGrid/>`, "write its type arguments"},
		{`<components.TfGrid[TfTsk]/>`, "is no instantiation of TfGrid the app registers"},
		{`<components.TfGrid[TfOrder]/>`, ""},
	} {
		_, err := tfBody(t, c.tag, map[string]string{"tf-grid": "<b>x</b>"}, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.tag, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.tag, err, c.want)
		}
	}
	_, err := tfBody(t, `<components.TfGrid/>`, map[string]string{"tf-grid": "<b>x</b>"}, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
	if err == nil || !strings.Contains(err.Error(), "TfGrid[TfOrder]") || !strings.Contains(err.Error(), "TfGrid[TfTask]") {
		t.Errorf("the error names the instantiations: %v", err)
	}
}
