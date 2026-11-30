package search

import (
	"fmt"
	"strings"
)

type Bool struct {
	FieldMeta `json:"meta,omitempty"`
	Value     bool `json:"value,omitempty"`
}

func (q *Query) ExpressionBool(key string) (f Bool) {
	values := q.QualifierTerms(key)
	if len(values) == 0 {
		return
	}

	value := values[0]
	f.Present = true
	f.Name = key
	f.Token = value.Token()

	switch strings.ToLower(value.Qualifier.Value) {
	case "true", "yes", "1":
		f.Value = true
	case "false", "no", "0":
		f.Value = false
	default:
		f.Error = fmt.Errorf("invalid boolean: %s (use true or false)", value.Qualifier.Value)
		return
	}

	if value.Not {
		f.Value = !f.Value
	}
	return
}
