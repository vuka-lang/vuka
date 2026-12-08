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
		{`<components.TfGrid/>`, "write the type arguments in the tag"},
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

func TestGenericInstantiationInferredFromAttributes(t *testing.T) {
	grids := map[string]string{"tf-grid": gridMarkup}
	body, err := tfBody(t, `<components.TfGrid rows={Tasks} row={func(r TfTask) { <i>{r.Title}</i> }}/><components.TfGrid rows={Orders} row={func(r TfOrder) { <b>{r.Number}</b> }}/>`,
		grids, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
	if err != nil {
		t.Fatal(err)
	}
	_ = body
	for _, c := range []struct{ tag, want string }{
		{`<components.TfGrid rows={Names}/>`, "which no registered instantiation of TfGrid takes"},
		{`<components.TfGrid rows={Tasks} row={func(r TfOrder) { <i>x</i> }}/>`, ""},
		{`<components.TfGrid row={func(r TfTask) { <i>x</i> }}/>`, "it can't tell which"},
	} {
		_, err := tfBody(t, c.tag, grids, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.tag, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.tag, err, c.want)
		}
	}
}

func TestGenericInferenceNamesTheInstantiationItPicked(t *testing.T) {
	body, err := tfBody(t, `<components.TfGrid rows={Orders}/>`, map[string]string{"tf-grid": "<u>{len(Rows)}</u>"}, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
	if err != nil || !strings.Contains(body, "<u>0</u>") {
		t.Fatalf("%v\n%s", err, body)
	}
}

func TestGenericInferenceFromTypedMarkup(t *testing.T) {
	grids := map[string]string{"tf-grid": gridMarkup}
	for _, c := range []struct{ tag, want string }{
		{`for _, g := range Groups {<components.TfGrid rows={g} row={func(r TfTask) { <i>{r.Title}</i> }}/>}`, ""},
		{`for _, g := range Groups {<components.TfGrid rows={g[0:1]}/>}`, "it can't tell which"},
		{`<components.TfGrid rows={Pending()} row={func(r TfOrder) { <b>{r.Number}</b> }}/>`, ""},
		{`for _, n := range Names {<components.TfGrid rows={n}/>}`, "which no registered instantiation of TfGrid takes"},
	} {
		_, err := tfBody(t, c.tag, grids, &TfGrid[TfTask]{}, &TfGrid[TfOrder]{})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.tag, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.tag, err, c.want)
		}
	}
}
