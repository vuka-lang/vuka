package embed

import (
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/embed/v2/internal/importstest/money"
)

const moneyImport = "github.com/vuka-lang/vuka/embed/v2/internal/importstest/money"

func TestImportsMissingFromTheRegistry(t *testing.T) {
	names := calledImports([]byte(`{"call":"strings.ToUpper","args":[]} {"call":"a/b.C"} {"call":"strings.ToUpper"}`))
	if strings.Join(names, ",") != "a/b.C,strings.ToUpper" {
		t.Fatal(names)
	}
	RegisterImports(map[string]any{"strings.ToUpper": strings.ToUpper})
	if len(Registered()) == 0 {
		t.Fatal("nothing registered")
	}
}

func TestImportsCallErrors(t *testing.T) {
	RegisterImports(map[string]any{"strings.ToUpper": strings.ToUpper, moneyImport + ".Parse": money.Parse})
	b := &bridge{}
	for name, c := range map[string]struct {
		req  string
		args []any
		want string
	}{
		"unregistered": {"x/y.Z", nil, "isn't registered"},
		"arity":        {"strings.ToUpper", nil, "takes 1 arguments, not 0"},
		"type":         {"strings.ToUpper", []any{map[string]any{"a": 1}}, "argument 1"},
		"error":        {moneyImport + ".Parse", []any{"x"}, "isn't an amount"},
	} {
		_, err := b.callByName(c.req, c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
