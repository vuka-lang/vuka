package vuka

import "fmt"

// FormsConfig is how forms render, app-wide, as full vuka's ui.Configure
// sets it.
type FormsConfig struct {
	// MarkRequired says "(required)" on required fields instead of
	// "(optional)" on the others.
	MarkRequired bool
	// RequiredAttr writes the required attribute on required fields.
	RequiredAttr bool
	// BrowserChecks lets the browser check what it can before a submit;
	// forms are novalidate otherwise, and the server's messages the ones
	// read.
	BrowserChecks bool
	// Messages is the catalogue by language ("en", "sw", "pt-BR"), each
	// message by key: a rule's ("validate.required"), the form's own
	// ("form.problem") or a label's text. The visitor's Accept-Language
	// picks one.
	Messages map[string]map[string]string
}

// Forms sets how every form renders and which messages it speaks.
func Forms(cfg FormsConfig) Option {
	return func(c *config) error {
		for lang, msgs := range cfg.Messages {
			if lang == "" {
				return fmt.Errorf("vuka.Forms: a catalogue's language is a tag (\"en\", \"pt-BR\"), not empty")
			}
			for k, v := range msgs {
				if k == "" || v == "" {
					return fmt.Errorf("vuka.Forms: %s: a message has a key and a text", lang)
				}
			}
		}
		c.forms = &cfg
		return nil
	}
}

// manifest is the config as the manifest's "forms".
func (f *FormsConfig) manifest() map[string]any {
	m := map[string]any{}
	if f.MarkRequired {
		m["mark_required"] = true
	}
	if f.RequiredAttr {
		m["required_attr"] = true
	}
	if f.BrowserChecks {
		m["browser_checks"] = true
	}
	if len(f.Messages) > 0 {
		m["messages"] = f.Messages
	}
	return m
}
