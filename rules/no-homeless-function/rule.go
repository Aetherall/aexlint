package no_homeless_function

import (
	"fmt"

	"github.com/microsoft/typescript-go/shim/ast"
	"github.com/typescript-eslint/tsgolint/internal/aexlint/model"
	"github.com/typescript-eslint/tsgolint/internal/rule"
)

var held = map[model.Grouping]string{
	model.FreeGrouping:    "lives in its module",
	model.GroupedGrouping: "is grouped by name with other functions",
	model.PrivateGrouping: "is a private method using no state of its class",
}

func check(ctx rule.RuleContext, a *model.Analyzer, n *ast.Node) {
	h, ok := a.HomelessOf(n)
	if !ok {
		return
	}
	name, home := model.Text(h.Name, 40), h.Home.Type.Name
	var description string
	switch {
	case h.Home.Unpacked:
		description = fmt.Sprintf("`%s` %s, and its callers unpack fields of a `%s` into it: move to `%s`.", name, held[h.Grouping], home, home)
	case h.Home.Kind == model.FactoryHome:
		description = fmt.Sprintf("`%s` builds a `%s` but %s: factory on `%s`.", name, home, held[h.Grouping], home)
	case h.Home.Kind == model.CommandHome:
		description = fmt.Sprintf("`%s` reads the result of the `%s` it sends to a collaborator but %s: move to `%s`.", name, home, held[h.Grouping], home)
	case h.Home.Kind == model.CollaboratorHome:
		description = fmt.Sprintf("`%s` works with a `%s` but %s: move into `%s`.", name, home, held[h.Grouping], home)
	default:
		description = fmt.Sprintf("`%s` reads a `%s` but %s: move to `%s`.", name, home, held[h.Grouping], home)
	}
	ctx.ReportNode(h.Name, rule.RuleMessage{
		Id:          "homelessFunction",
		Description: description,
		Help:        fmt.Sprintf("This knowledge belongs to `%s`, but readers of `%s` cannot find it here, so the next one writes it again. A module, a static-only class or an object of functions groups code by name, not by what it knows. Put it on `%s`, where it can use the type's own members.", home, home, home),
	})
}

var Rule = rule.Rule{
	Name: "aexlint/no-homeless-function",
	Run: func(ctx rule.RuleContext, options any) rule.RuleListeners {
		model.ParseOptions("no-homeless-function", options)
		a := model.NewAnalyzer(ctx)
		visit := func(n *ast.Node) { check(ctx, a, n) }
		return rule.RuleListeners{
			ast.KindFunctionDeclaration: visit,
			ast.KindFunctionExpression:  visit,
			ast.KindArrowFunction:       visit,
			ast.KindMethodDeclaration:   visit,
		}
	},
}
