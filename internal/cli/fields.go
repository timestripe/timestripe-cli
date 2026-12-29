package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/timestripe/timestripe-cli/internal/output"
)

const fieldsFlag = "fields"

// withFields adds --fields to a command that renders resources of type T.
//
// Names are checked in PreRunE so that a typo fails before authentication and,
// on create and update, before anything is written.
func withFields[T any](cmd *cobra.Command) *cobra.Command {
	allowed := jsonFieldNames[T]()
	cmd.Flags().StringSlice(fieldsFlag, nil, "comma-separated fields to return, e.g. "+strings.Join(exampleFields(allowed), ",")+" (default all)")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed(fieldsFlag) && len(selectedFields(cmd)) == 0 {
			return fmt.Errorf("--%s: no fields given\nvalid: %s", fieldsFlag, strings.Join(allowed, ", "))
		}
		return validateEnumSlice(cmd, fieldsFlag, selectedFields(cmd), allowed)
	}
	_ = cmd.RegisterFlagCompletionFunc(fieldsFlag, func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		prefix := toComplete[:strings.LastIndex(toComplete, ",")+1]
		out := make([]string, len(allowed))
		for i, name := range allowed {
			out[i] = prefix + name
		}
		return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveNoSpace
	})
	return cmd
}

func exampleFields(allowed []string) []string {
	var out []string
	for _, name := range []string{"id", "name", "type", "email", "description"} {
		if slices.Contains(allowed, name) && len(out) < 2 {
			out = append(out, name)
		}
	}
	return out
}

func jsonFieldNames[T any]() []string {
	var names []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[T]()) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
			names = append(names, name)
		}
	}
	return names
}

// selectedFields returns the --fields names in the order given, without
// duplicates, or nil when the flag is unset or not defined on cmd.
func selectedFields(cmd *cobra.Command) []string {
	if !cmd.Flags().Changed(fieldsFlag) {
		return nil
	}
	raw, err := cmd.Flags().GetStringSlice(fieldsFlag)
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range raw {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func fieldsParam(cmd *cobra.Command) *string {
	fields := selectedFields(cmd)
	if len(fields) == 0 {
		return nil
	}
	v := strings.Join(fields, ",")
	return &v
}

// project keeps only the selected fields of a resource. The typed structs
// cannot be rendered directly: a required field the server left out would show
// up as a misleading zero value.
func project(v any, fields []string) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var all map[string]any
	if err := dec.Decode(&all); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(fields))
	for _, name := range fields {
		out[name] = plainNumbers(all[name])
	}
	return out, nil
}

// plainNumbers replaces json.Number, which the YAML encoder would quote.
func plainNumbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k := range v {
			v[k] = plainNumbers(v[k])
		}
	case []any:
		for i := range v {
			v[i] = plainNumbers(v[i])
		}
	}
	return v
}

func fieldsTabular(items []map[string]any, fields []string) (*output.Tabular, error) {
	t := &output.Tabular{}
	for _, name := range fields {
		t.Headers = append(t.Headers, strings.ToUpper(name))
	}
	for _, item := range items {
		row := make([]string, len(fields))
		for i, name := range fields {
			switch v := item[name].(type) {
			case nil:
			case string:
				row[i] = v
			default:
				b, err := json.Marshal(v)
				if err != nil {
					return nil, err
				}
				row[i] = string(b)
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t, nil
}
