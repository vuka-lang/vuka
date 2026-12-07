package hostir

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCanTakesAPermOrAnAbilityAndARecord(t *testing.T) {
	for in, ok := range map[string]bool{
		`{"op":"can","args":[{"lit":"orders.read"}]}`:               true,
		`{"op":"can","args":[{"lit":"update"},{"p":["order"]}]}`:    true,
		`{"op":"can","args":[]}`:                                    false,
		`{"op":"can","args":[{"lit":"a"},{"lit":"b"},{"lit":"c"}]}`: false,
		`{"op":"!","args":[{"lit":"a"},{"lit":"b"}]}`:               false,
	} {
		var x Expr
		err := json.Unmarshal([]byte(in), &x)
		if ok && err != nil || !ok && (err == nil || !strings.Contains(err.Error(), "operands")) {
			t.Errorf("%s: %v", in, err)
		}
		if ok {
			if out, _ := json.Marshal(x); string(out) != in {
				t.Errorf("round trip: %s -> %s", in, out)
			}
		}
	}
}

func TestSharedIsACtxMember(t *testing.T) {
	v, _ := Builtin(CtxName)
	if !strings.Contains(strings.Join(v.Fields, " "), SharedName) {
		t.Fatalf("ctx's fields: %v", v.Fields)
	}
}
