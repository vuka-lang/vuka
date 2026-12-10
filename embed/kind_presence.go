package vuka

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/vuka-lang/ui/v2/live/host"
)

// Presence is the members of a topic: who is on it now, by key, each with
// the meta of every page tracking under that key. The engine fills it in
// as the page renders, and renders the page again when someone joins or
// leaves; it is never part of the page's state, so handlers don't read it.
// The tag names the topic, a constant (`topic:"lobby"`) or a field holding
// it (`topic:"{Room}"`). M is the type of a member's meta, as Track gives
// it:
//
//	Online vuka.Presence[Member] `topic:"{Room}"`
//
//	<ul>for _, p := range Online { <li>{p.Key} ({len(p.Metas)})</li> }</ul>
type Presence[M any] struct{}

// PresenceMember is a member of a topic as markup reads it: its key, and a
// meta for each page tracking under it, in the order they joined (one
// person with two tabs open is one key with two metas).
type PresenceMember[M any] struct {
	Key   string `json:"key"`
	Metas []M    `json:"metas"`
}

// PresenceDiff is what changed on a topic, delivered to the Info of a page
// subscribed to it (Message.Presence): the members that joined and left,
// by key, each with the metas of the memberships that came or went.
type PresenceDiff struct {
	Joins  map[string][]json.RawMessage
	Leaves map[string][]json.RawMessage
}

// presenceList is how the schema reads a Presence's member type without
// its type parameter.
type presenceList interface{ listType() reflect.Type }

func (Presence[M]) listType() reflect.Type { return reflect.TypeFor[[]PresenceMember[M]]() }

// presenceTopic is a presence field's topic: a constant, or the field
// holding it.
type presenceTopic struct {
	value string
	field string
}

// kindPresence is a vuka.Presence: a topic's members, the engine's to
// fill in, never state a call carries.
var kindPresence = registerKind(&kindSpec{
	name:  "presence",
	match: func(f reflect.StructField, _ *depSet) bool { return isPresence(f.Type) },
	build: func(fi *fieldInfo, f reflect.StructField) error {
		t, err := presenceTopicOf(f.Tag.Get("topic"))
		if err != nil {
			return fmt.Errorf("vuka.Presence: %w", err)
		}
		fi.topic = t
		return nil
	},
	manifest: func(s *pageSchema, fi *fieldInfo) map[string]any {
		if fi.topic.field != "" {
			return map[string]any{"kind": "presence", "topic": map[string]any{"path": []string{fi.topic.field}}}
		}
		return map[string]any{"kind": "presence", "topic": map[string]any{"const": fi.topic.value}}
	},
})

func isPresence(t reflect.Type) bool { return isMarker(t, "Presence[") }

// presenceTopicOf reads a topic tag: "lobby", or "{Room}".
func presenceTopicOf(tag string) (*presenceTopic, error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, fmt.Errorf(`name its topic: topic:"lobby", or topic:"{Room}" for the topic a field holds`)
	}
	if name, ok := strings.CutPrefix(tag, "{"); ok {
		name, ok = strings.CutSuffix(name, "}")
		if !ok || name == "" || strings.ContainsAny(name, "{}") {
			return nil, fmt.Errorf("topic %q: a topic is a constant or one field, {Room}; hold a computed topic (\"room:\" + Room) in a field set in Mount", tag)
		}
		return &presenceTopic{field: strings.TrimSpace(name)}, nil
	}
	if strings.ContainsAny(tag, "{}") {
		return nil, fmt.Errorf("topic %q: a topic is a constant or one field, {Room}; hold a computed topic (\"room:\" + Room) in a field set in Mount", tag)
	}
	return &presenceTopic{value: tag}, nil
}

// checkPresence checks that each presence field naming a field names one
// the state holds as text.
func checkPresence(s *pageSchema) error {
	for _, fi := range s.fields {
		if fi.kind != kindPresence || fi.topic.field == "" {
			continue
		}
		i := s.fieldNamed(fi.topic.field)
		if i < 0 {
			return fmt.Errorf("embed: %s.%s's topic is the field %s, which %s has no state field of", s.name, fi.name, fi.topic.field, s.name)
		}
		of := s.fields[i]
		t := of.valueOf(reflect.New(s.typ).Elem().FieldByIndex(of.idx)).Type()
		if t.Kind() != reflect.String {
			return fmt.Errorf("embed: %s.%s's topic is the field %s, a %s: a topic is a string", s.name, fi.name, fi.topic.field, t)
		}
	}
	return nil
}

// presenceDiffOf is the engine's diff as Info is given it.
func presenceDiffOf(d *host.PresenceDiff) *PresenceDiff {
	metas := func(m map[string]host.PresenceMetas) map[string][]json.RawMessage {
		out := make(map[string][]json.RawMessage, len(m))
		for k, pm := range m {
			l := make([]json.RawMessage, len(pm.Metas))
			for i, v := range pm.Metas {
				l[i], _ = json.Marshal(v)
			}
			out[k] = l
		}
		return out
	}
	return &PresenceDiff{Joins: metas(d.Joins), Leaves: metas(d.Leaves)}
}
