package transpile_test

import (
	"reflect"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// A component's params and content are known even when its markup calls
// a component the build lacks.
func TestHostComponentInfo(t *testing.T) {
	got := transpile.HostComponents([]transpile.HostTemplate{
		{Name: "components/card.vuka.html", Src: []byte(`<section><h2>{title}</h2><b>{kind}</b>
if children {
<div>{children}</div>
}
<components.Missing/></section>`)},
		{Name: "components/icon.vuka.html", Src: []byte(`<i class={name}></i>`)},
	})
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	if !reflect.DeepEqual(names, []string{"components.Card", "components.Icon"}) {
		t.Fatalf("%v", names)
	}
	var params []string
	for _, p := range got[0].Params {
		params = append(params, p.Name)
	}
	if !got[0].Children || !reflect.DeepEqual(params, []string{"kind", "title"}) {
		t.Fatalf("%+v", got[0])
	}
}
