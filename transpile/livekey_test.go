package transpile_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vuka-lang/vuka/v2/transpile"
)

// liveRoom is a .vuka.html live page whose struct header holds @@.
const liveRoom = `<script lang="go">
package main

import ui "vukatest.local/opttarget"

type Count int

type Room struct {
	@@
}
</script>

<p>{Name}</p>
`

// liveFeed is a .vuka file declaring a live component holding @@.
const liveFeed = `package main

import ui "vukatest.local/opttarget"

type Feed struct {
	@@
}
`

func roomFiles(fields string) map[string]string {
	return map[string]string{"room.vuka.html": strings.Replace(liveRoom, "@@", fields, 1)}
}

func feedFiles(fields string) map[string]string {
	return map[string]string{"feed.vuka": strings.Replace(liveFeed, "@@", fields, 1)}
}

// TestLiveKeyLowering: ui.Live{Key: …} is cut from the struct, which still
// embeds ui.Live, and the type gets a BroadcastKey method returning the key.
func TestLiveKeyLowering(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"public on a template": {roomFiles("ui.Live{Key: \"\"}\n\tName string"),
			[]string{`func (p *Room) BroadcastKey() string { return "" }`}},
		"a field": {roomFiles("ui.Live{Key: Name}\n\tName string"),
			[]string{`func (p *Room) BroadcastKey() string { return p.Name }`}},
		"concatenation": {roomFiles("ui.Live{Key: Name + \":\" + Lang}\n\tName string\n\tLang string"),
			[]string{`func (p *Room) BroadcastKey() string { return p.Name + ":" + p.Lang }`}},
		"an integer field": {roomFiles("ui.Live{Key: \"room-\" + Seat}\n\tName string\n\tSeat int32"),
			[]string{`return "room-" + strconv.FormatInt(int64(p.Seat), 10) }`, `"strconv"`}},
		"an unsigned named integer and a named string": {roomFiles("ui.Live{Key: (Tier) + Name}\n\tName Label\n\tTier uint8"),
			[]string{`return (strconv.FormatUint(uint64(p.Tier), 10)) + string(p.Name)`}},
		"a .vuka file": {feedFiles("ui.Live{Key: Room}\n\tRoom string\n\tsize int"),
			[]string{`func (p *Feed) BroadcastKey() string { return p.Room }`}},
	} {
		if strings.Contains(name, "named string") {
			c.files["label.go"] = "package main\n\ntype Label string\n"
		}
		src, err := compileFiles(c.files)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(src, "ui.Live{") {
			t.Errorf("%s: the literal is left in the Go:\n%s", name, src)
		}
		wantIn(t, src, c.want...)
	}
}

// TestLiveKeyErrors: the literal is a reserved config surface, and Key
// names the struct's own string and integer fields.
func TestLiveKeyErrors(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"empty":               {roomFiles("ui.Live{}\n\tName string"), "E0313 room.vuka.html:9:9: ui.Live{} sets nothing"},
		"unknown word":        {roomFiles("ui.Live{Kye: Name}\n\tName string"), "E0313 room.vuka.html:9:10: ui.Live has no setting Kye; its settings are Key; did you mean Key?"},
		"no word":             {roomFiles("ui.Live{Name}\n\tName string"), "E0313 room.vuka.html:9:10: ui.Live's settings are written Key: value"},
		"twice":               {roomFiles("ui.Live{Key: Name, Key: \"\"}\n\tName string"), "E0313 room.vuka.html:9:21: ui.Live sets Key twice"},
		"unreadable":          {roomFiles("ui.Live{Key: }\n\tName string"), "E0313 room.vuka.html:9:9: can't read ui.Live{Key: }"},
		"a call":              {roomFiles("ui.Live{Key: Name + lang()}\n\tName string"), "E0314 room.vuka.html:9:22: Key is string literals and Room's own fields joined with +, and lang() is neither"},
		"a selector":          {feedFiles("ui.Live{Key: p.Room}\n\tRoom string"), "E0314 feed.vuka:6:15: Key is string literals and Feed's own fields joined with +, and p.Room is neither"},
		"no such field":       {roomFiles("ui.Live{Key: Nmae}\n\tName string"), "E0314 room.vuka.html:9:15: Key names Nmae, which is no field of Room; its fields a key can name are Name; did you mean Name?"},
		"a slice field":       {roomFiles("ui.Live{Key: Tags}\n\tName string\n\tTags []string"), "E0314 room.vuka.html:9:15: Key names Tags, a []string field: a key's fields are strings or integers"},
		"an unexported field": {feedFiles("ui.Live{Key: room}\n\troom string"), "E0314 feed.vuka:6:15: Key names room, an unexported field of Feed"},
		"SharedLive":          {feedFiles("ui.SharedLive{Key: \"\"}"), "E0315 feed.vuka:6:15: ui.SharedLive takes no settings"},
		"another embed":       {feedFiles("ui.Node{Key: \"\"}"), "E0315 feed.vuka:6:9: ui.Node takes no settings"},
		"a hand-written method": {map[string]string{"feed.vuka": strings.Replace(liveFeed, "@@", "ui.Live{Key: Room}\n\tRoom string", 1) + "\nfunc (p *Feed) BroadcastKey() string { return p.Room }\n"},
			"E0316 feed.vuka:6:9: Feed declares its broadcast key twice"},
		"a method in a .go file": {map[string]string{"room.vuka.html": strings.Replace(liveRoom, "@@", "ui.Live{Key: \"\"}\n\tName string", 1), "key.go": "package main\n\nfunc (p *Room) BroadcastKey() string { return \"\" }\n"},
			"E0316 room.vuka.html:9:9: Room declares its broadcast key twice"},
	} {
		_, err := compileFiles(c.files)
		if err == nil {
			t.Errorf("%s: compiled; want %s", name, c.want)
			continue
		}
		if got := codes(err); !strings.Contains(got, c.want) {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, c.want)
		}
	}
}

// TestLiveKeyURLWarning: Key naming a field the URL sets is W0315: the URL
// is already in a shared render's key.
func TestLiveKeyURLWarning(t *testing.T) {
	res, err := compileShapes(roomFiles("ui.Live{Key: Category + Name}\n\tName string\n\tCategory string `url:\"category\"`"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range res.Files {
		for _, w := range o.Warnings {
			got = append(got, string(w.Code)+" "+w.Pos.String()+": "+w.Msg)
		}
	}
	want := "W0315 room.vuka.html:9:15: Category is read from the URL"
	if len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Fatalf("warnings %q, want one %s…", got, want)
	}
}

// TestLiveKeyOffsets: the literal is cut without moving anything after it:
// an error further down the file is at its own line and column, in both
// file kinds.
func TestLiveKeyOffsets(t *testing.T) {
	const after = "\nfunc (p *%s) count() int { return 1 }\n\nfunc (p *%s) size() (int, error) { return p.count()?, nil }\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"template": {map[string]string{"room.vuka.html": strings.Replace(strings.Replace(liveRoom, "@@", "ui.Live{Key: Name + \"-\" + \"x\"}\n\tName string", 1), "</script>", fmt.Sprintf(after, "Room", "Room")+"</script>", 1)},
			"room.vuka.html:15:54"},
		"vuka": {map[string]string{"feed.vuka": strings.Replace(liveFeed, "@@", "ui.Live{Key: Room + \"-\" + \"x\"}\n\tRoom string", 1) + fmt.Sprintf(after, "Feed", "Feed")},
			"feed.vuka:12:54"},
	} {
		_, err := compileFiles(c.files)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error at %s", name, err, c.want)
		}
	}
}

// TestLiveKeyShape: a template's shape reads the struct with the literal
// as embedding ui.Live, its fields where they are.
func TestLiveKeyShape(t *testing.T) {
	src := strings.Replace(liveRoom, "@@", "ui.Live{Key: Name}\n\tName string", 1)
	sh, err := transpile.ParseShapeFile("room.vuka.html", []byte(src))
	if err != nil || sh == nil {
		t.Fatalf("shape %v, %v", sh, err)
	}
	if !sh.Live || !sh.EmbedsLive || len(sh.Fields) != 2 || sh.Fields[0].Type != "ui.Live" || sh.Fields[1].Name != "Name" || sh.Fields[1].Line != 10 {
		t.Errorf("shape %+v", sh)
	}
}
