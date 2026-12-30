package ast_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/internal/ast"
	"github.com/microsoft/TypeScript/tsc/internal/core"
	"github.com/microsoft/TypeScript/tsc/internal/parser"
	"gotest.tools/v3/assert"
)

func parseJSForRequireCalls(text string) *ast.SourceFile {
	return parser.ParseSourceFile(ast.SourceFileParseOptions{FileName: "/a.js", PathKey: "/a.js"}, text, core.ScriptKindJS)
}

func requireCallSpecifiers(file *ast.SourceFile) []string {
	var specifiers []string
	ast.ForEachDynamicImportOrRequireCall(file, true /*includeTypeSpaceImports*/, true /*requireStringLiteralLikeArgument*/, func(_ *ast.Node, argument *ast.Expression) bool {
		specifiers = append(specifiers, argument.Text())
		return false
	})
	return specifiers
}

func TestForEachDynamicImportOrRequireCallInJS(t *testing.T) {
	t.Parallel()

	// The JSDoc comments add reparsed statements, whose ranges are nested in those of the statements that follow them.
	file := parseJSForRequireCalls(`/** @import { A } from "type-a" */
const a = require("a");
/**
 * @typedef {import("type-b").B} B
 * @typedef {import("type-c").C} C
 */
const b = require("b"), c = import("c");
function f() {
    /** @type {import("type-d").D} */
    const d = require("d");
    return [require("e"), () => require("f")];
}
// require("comment")
exports.g = require("g");
/** @typedef {import("type-h").H} H */
// import require("comment")
`)
	assert.DeepEqual(t, requireCallSpecifiers(file), []string{
		"a", "type-b", "type-c", "b", "c", "type-d", "d", "e", "f", "g", "type-h",
	})
}

func BenchmarkForEachDynamicImportOrRequireCall(b *testing.B) {
	for _, count := range []int{1_000, 10_000} {
		b.Run(fmt.Sprintf("requires=%d", count), func(b *testing.B) {
			var text strings.Builder
			for i := range count {
				fmt.Fprintf(&text, "var _%d = require(\"./%d\");\n", i, i)
			}
			file := parseJSForRequireCalls(text.String())
			for b.Loop() {
				ast.ForEachDynamicImportOrRequireCall(file, true, true, func(_ *ast.Node, _ *ast.Expression) bool { return false })
			}
		})
	}
}
