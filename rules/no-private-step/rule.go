package no_private_step

import (
	"fmt"

	"github.com/microsoft/typescript-go/shim/ast"
	"github.com/typescript-eslint/tsgolint/internal/aexlint/model"
	"github.com/typescript-eslint/tsgolint/internal/rule"
)

func callerName(caller *ast.Node) string {
	if caller == nil {
		return "its caller"
	}
	if caller.Kind == ast.KindConstructor {
		return "constructor"
	}
	if name := caller.Name(); name != nil {
		return model.Text(name, 40)
	}
	return "its caller"
}

func check(ctx rule.RuleContext, a *model.Analyzer, n *ast.Node) {
	s, ok := a.PrivateStepOf(n)
	if !ok {
		return
	}
	name := model.Text(n.Name(), 40)
	var message rule.RuleMessage
	switch s.Home.Kind {
	case model.InlineHome:
		caller := callerName(s.Home.Caller)
		message = rule.RuleMessage{
			Id:          "onceCalledStep",
			Description: fmt.Sprintf("`%s` is a private step called only by `%s`: inline into `%s`.", name, caller, caller),
			Help:        "A private method called once splits its caller without encapsulating anything: the reader jumps to it and back, and the caller's real size stays hidden. Inline it, so the caller shows its whole work.",
		}
	case model.CollaboratorHome:
		field, home := model.Text(s.Field.Name(), 40), s.Home.Type.Name
		message = rule.RuleMessage{
			Id:          "collaboratorStep",
			Description: fmt.Sprintf("`%s` only uses `this.%s` to call a `%s`: move into `%s`.", name, field, home, home),
			Help:        fmt.Sprintf("The method knows how to use `%s` and nothing of its own class, so other users of `%s` cannot reuse it. Make it a member of `%s`.", home, home, home),
		}
	default:
		field, home := model.Text(s.Field.Name(), 40), s.Home.Type.Name
		message = rule.RuleMessage{
			Id:          "valueStep",
			Description: fmt.Sprintf("`%s` reads a `%s` it is given and uses only `this.%s` of its class: move to `%s`.", name, home, field, home),
			Help:        fmt.Sprintf("The method encodes knowledge of `%s`, which readers of that type cannot find here. Make it a member of `%s`, given what it needs from this class.", home, home),
		}
	}
	ctx.ReportNode(n.Name(), message)
}

var Rule = rule.Rule{
	Name: "aexlint/no-private-step",
	Run: func(ctx rule.RuleContext, options any) rule.RuleListeners {
		model.ParseOptions("no-private-step", options)
		a := model.NewAnalyzer(ctx)
		return rule.RuleListeners{ast.KindMethodDeclaration: func(n *ast.Node) { check(ctx, a, n) }}
	},
}
