package tooldoc

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Conventions configures [CheckConventions].
type Conventions struct {
	// UpstreamNames lists tools whose name and argument names an upstream
	// tool provider owns. Their names are only held to the MCP
	// specification; the annotations and the output schema are still
	// checked.
	UpstreamNames []string
}

var (
	specToolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	snakeCase    = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	camelCase    = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
)

// pagingStyles are argument names, lower case without underscores, of paging
// styles that limit and cursor replace.
var pagingStyles = []string{"page", "pagesize", "pagetoken", "perpage", "offset", "maxresults", "continue"}

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules ("spec:") or the toolkit's tool
// conventions ("convention:"), documented in docs/conventions.md.
func CheckConventions(tools []Tool, c Conventions) error {
	var errs []error
	for _, tool := range sortedByName(tools) {
		input, err := inputSchema(tool)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		output, err := outputSchema(tool)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		var spec, convention []string
		if !specToolName.MatchString(tool.Name) {
			spec = append(spec, "name must be 1 to 128 characters of A-Z, a-z, 0-9, _, - and .")
		}
		if !slices.Contains(c.UpstreamNames, tool.Name) {
			convention = append(convention, nameViolations(tool.Name, input)...)
			convention = append(convention, pagingViolations(input, output)...)
		}
		convention = append(convention, annotationViolations(tool)...)
		if output == nil {
			convention = append(convention, "no output schema")
		}

		for _, msg := range spec {
			errs = append(errs, fmt.Errorf("%s: spec: %s", tool.Name, msg))
		}
		for _, msg := range convention {
			errs = append(errs, fmt.Errorf("%s: convention: %s", tool.Name, msg))
		}
	}
	return errors.Join(errs...)
}

// nameViolations checks the tool name and every property name in its input
// schema.
func nameViolations(name string, input any) []string {
	var found []string
	if !snakeCase.MatchString(name) {
		found = append(found, "name is not snake_case")
	}
	walkSchema("", "", input, func(path, property string, _ map[string]any) {
		if property != "" && !camelCase.MatchString(property) {
			found = append(found, fmt.Sprintf("argument %s is not camelCase", path))
		}
	})
	return found
}

// pagingViolations checks the top-level arguments against the limit and
// cursor convention and, for a tool that takes a cursor, its output schema.
func pagingViolations(input, output any) []string {
	args := properties(input)
	var found []string
	for _, name := range sortedKeys(args) {
		if slices.Contains(pagingStyles, strings.ToLower(strings.ReplaceAll(name, "_", ""))) {
			found = append(found, fmt.Sprintf("argument %s pages another way: use limit and cursor", name))
		}
	}
	limit, hasLimit := args["limit"]
	if hasLimit && schemaType(limit) != "integer" {
		found = append(found, "argument limit is not an integer")
	}
	cursor, hasCursor := args["cursor"]
	if !hasCursor {
		return found
	}
	if schemaType(cursor) != "string" {
		found = append(found, "argument cursor is not a string")
	}
	if !hasLimit {
		found = append(found, "takes a cursor without a limit argument")
	}
	if schemaType(properties(output)["nextCursor"]) != "string" {
		found = append(found, "takes a cursor but its output schema has no string nextCursor")
	}
	return found
}

// annotationViolations reports hints left off the wire and a tool that
// claims to be both read-only and destructive.
func annotationViolations(tool Tool) []string {
	var unset []string
	for _, hint := range []struct {
		name  string
		value *bool
	}{
		{"destructiveHint", tool.Destructive},
		{"idempotentHint", tool.Idempotent},
		{"openWorldHint", tool.OpenWorld},
		{"readOnlyHint", tool.ReadOnly},
	} {
		if hint.value == nil {
			unset = append(unset, hint.name)
		}
	}
	var found []string
	if len(unset) > 0 {
		found = append(found, "annotations leave "+strings.Join(unset, ", ")+" unset")
	}
	if isTrue(tool.ReadOnly) && isTrue(tool.Destructive) {
		found = append(found, "readOnlyHint and destructiveHint are both true")
	}
	return found
}

func isTrue(b *bool) bool { return b != nil && *b }

func properties(schema any) map[string]any {
	node, _ := schema.(map[string]any)
	props, _ := node["properties"].(map[string]any)
	return props
}

func schemaType(schema any) string {
	node, _ := schema.(map[string]any)
	t, _ := node["type"].(string)
	return t
}
