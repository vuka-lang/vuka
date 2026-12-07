package embed

import (
	"context"
	"reflect"
)

// Manifest is the manifest the engine was built from.
func (a *App) Manifest(ctx context.Context) ([]byte, error) {
	b, err := a.ready(ctx)
	if err != nil {
		return nil, err
	}
	return b.manifest, nil
}

// Resolve is the schema the bridge answers a component name with.
func (a *App) Resolve(ctx context.Context, component string) (string, error) {
	b, err := a.ready(ctx)
	if err != nil {
		return "", err
	}
	s, err := b.br.schema(component)
	if err != nil {
		return "", err
	}
	return s.name, nil
}

// QualifiedNames are the names the pages' types get.
func QualifiedNames(protos ...any) []string {
	var schemas []*pageSchema
	for _, p := range protos {
		s, err := schemaOf(p, &depSet{types: map[reflect.Type]reflect.Value{}})
		if err != nil {
			panic(err)
		}
		schemas = append(schemas, s)
	}
	qualifyNames(schemas)
	var out []string
	for _, s := range schemas {
		out = append(out, s.name)
	}
	return out
}

// FileRoute is the path a page file serves.
func FileRoute(file string) string { return fileRoute(file) }
