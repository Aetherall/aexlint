package model_facts

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/microsoft/typescript-go/shim/ast"
	"github.com/microsoft/typescript-go/shim/core"
	"github.com/microsoft/typescript-go/shim/scanner"
	"github.com/typescript-eslint/tsgolint/internal/aexlint/model"
	"github.com/typescript-eslint/tsgolint/internal/rule"
)

var kinds = []string{"site", "test", "decision", "function", "gate", "guard", "entry", "boundary", "flow", "rejection", "contract", "callers", "result", "owner", "optional", "left", "write", "ending", "merge", "effect", "summary", "origin", "overwritten", "unaddressed", "scan", "buffer", "backing", "filter", "default", "ownkey", "local", "derivation", "homeless", "step"}

// selected reads the fact kinds to report from {"facts": [...]}, defaulting to all of them.
func selected(options any) map[string]bool {
	chosen := map[string]bool{}
	if object, ok := options.(map[string]any); ok {
		switch facts := object["facts"].(type) {
		case []string:
			for _, kind := range facts {
				chosen[kind] = true
			}
		case []any:
			for _, kind := range facts {
				if text, ok := kind.(string); ok {
					chosen[text] = true
				}
			}
		}
	}
	for kind := range chosen {
		if !slices.Contains(kinds, kind) {
			panic(fmt.Sprintf("model-facts: unknown fact kind %q", kind))
		}
	}
	if len(chosen) == 0 {
		for _, kind := range kinds {
			chosen[kind] = true
		}
	}
	return chosen
}

type probe struct {
	ctx    rule.RuleContext
	a      *model.Analyzer
	places model.Places
	kinds  map[string]bool
}

func (p *probe) report(kind string, n *ast.Node, description string) {
	if p.kinds[kind] {
		p.ctx.ReportNode(n, rule.RuleMessage{Id: kind, Description: clean(description)})
	}
}

func (p *probe) reportHead(kind string, fn *ast.Node, description string) {
	if !p.kinds[kind] {
		return
	}
	if name := fn.Name(); name != nil {
		p.report(kind, name, description)
		return
	}
	start := scanner.SkipTrivia(p.ctx.SourceFile.Text(), fn.Pos())
	end := fn.End()
	if body := fn.Body(); body != nil {
		end = max(start+1, body.Pos())
	}
	p.ctx.ReportRange(core.NewTextRange(start, end), rule.RuleMessage{Id: kind, Description: clean(description)})
}

// privateName matches the checker's numbering of a private name, which depends on the order it reads files in.
var privateName = regexp.MustCompile(`##\d+@`)

func clean(text string) string {
	return privateName.ReplaceAllString(strings.ReplaceAll(text, ast.InternalSymbolNamePrefix, "#"), "")
}

func claim(c model.Claim) string {
	accepted := "nothing"
	if len(c.Accepted) > 0 {
		accepted = c.Vocabulary.Display(c.Accepted)
	}
	return fmt.Sprintf("{%s} of {%s}", accepted, c.Vocabulary.Display(c.Domain))
}

func values(vs []model.Value) string {
	texts := []string{}
	for _, v := range vs {
		texts = append(texts, v.String())
	}
	return "[" + strings.Join(texts, ", ") + "]"
}

func (p *probe) field(f model.Field) string {
	if f.Name == "" {
		return "none"
	}
	locations := []string{}
	for _, d := range f.Declarations {
		locations = append(locations, p.places.Location(d))
	}
	slices.Sort(locations)
	return f.Name + " @ " + strings.Join(locations, ", ")
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (p *probe) site(n *ast.Node) {
	if !model.Root(n) {
		return
	}
	s := p.a.Classify(n)
	if s == nil {
		return
	}
	tests := []string{}
	for _, t := range s.Tests {
		tests = append(tests, t.Value.String()+" in "+claim(t.Claim))
	}
	message := fmt.Sprintf("site %s; tests %s; group %q; named %q; outcome %q", s.Canon, strings.Join(tests, ", "), s.Group, s.Named, s.Outcome)
	if s.Definition != nil {
		message += fmt.Sprintf("; defined at line %d", scanner.GetECMALineOfPosition(ast.GetSourceFileOfNode(s.Definition), scanner.SkipTrivia(ast.GetSourceFileOfNode(s.Definition).Text(), s.Definition.Pos()))+1)
	}
	if s.Rest != "" {
		message += fmt.Sprintf("; otherwise %s leads to %q", s.Inverse, s.Rest)
	}
	p.report("site", n, message)
}

func (p *probe) outermost(n *ast.Node) bool {
	q := n.Parent
	for q != nil && q.Kind == ast.KindParenthesizedExpression {
		q = q.Parent
	}
	if q == nil || !ast.IsExpression(q) {
		return true
	}
	_, ok := p.a.TestOf(q)
	return !ok
}

func (p *probe) test(n *ast.Node) {
	t, ok := p.a.TestOf(n)
	if !ok || !p.outermost(n) {
		return
	}
	parts := []string{"value " + t.Value.String(), "claim " + claim(t.Claim), "field " + p.field(p.a.FieldOf(t.Value.Node))}
	if t.Named != "" {
		parts = append(parts, "named "+t.Claim.Vocabulary.Display(strings.Split(t.Named, ",")))
	}
	if t.Claim.Presence() {
		if held, ok := p.a.Held(t.Value.Node); ok {
			parts = append(parts, "held "+t.Claim.Vocabulary.Display(held))
		}
		parts = append(parts, "relied "+yes(p.a.Relied(t)))
	}
	if property := p.a.Property(t); property != nil {
		parts = append(parts, "property "+p.a.FieldOf(t.Value.Node).Name, "declared "+claim(p.a.DeclaredClaim(t)))
	}
	if fact, ok := p.a.FieldTest(n); ok {
		parts = append(parts, "answered by "+p.answered(fact))
	}
	p.report("test", n, "test "+strings.Join(parts, "; "))
}

func (p *probe) answered(t model.Test) string {
	answers, ok := p.a.AnswersOf(t)
	if !ok {
		return "unknown"
	}
	found := []string{}
	if answers.Member != nil {
		found = append(found, "member "+answers.Member.Name)
	}
	for _, helper := range answers.Helpers {
		found = append(found, "helper "+helper.Name)
	}
	if len(found) == 0 {
		return "none"
	}
	return strings.Join(found, ", ")
}

func (p *probe) arm(d *model.Decision, b model.Branch) string {
	outcome := string(b.Outcome.Source)
	if b.Outcome.Commands {
		outcome += " with commands"
	}
	if len(b.Outcome.Values) > 0 {
		outcome += " " + strings.Join(b.Outcome.Values, " | ")
	}
	flags := []string{}
	if b.Complete {
		flags = append(flags, "complete")
	}
	if b.Tested {
		flags = append(flags, "tested")
	}
	return fmt.Sprintf("%s %s -> %s, control flow %d, built %d", claim(b.Claim), strings.Join(flags, " "), outcome, len(b.ControlFlow), len(p.a.Built(d, b)))
}

func (p *probe) decision(d *model.Decision) {
	arms := []string{}
	for _, b := range d.Arms {
		arms = append(arms, p.arm(d, b))
	}
	owner := "none"
	if d.Owner != nil {
		owner = d.Owner.Name + ", inside " + yes(d.Inside)
	}
	constructions := []string{}
	built := p.a.Constructions(d)
	for _, value := range slices.Sorted(maps.Keys(built)) {
		signatures := []string{}
		for _, c := range built[value] {
			signatures = append(signatures, c.Signature)
		}
		constructions = append(constructions, d.Vocabulary.Display([]string{value})+": "+strings.Join(signatures, "; "))
	}
	following := ""
	if d.Following != nil {
		following = "; following " + p.arm(d, *d.Following)
	}
	p.report("decision", d.Node, fmt.Sprintf("%s on %s; field %s; owner %s; arms %s; constructions [%s]%s",
		d.Form, model.Text(d.Node, 60), p.field(d.Field), owner, strings.Join(arms, " / "), strings.Join(constructions, " / "), following))
}

func (p *probe) function(f *model.Function) {
	answer := []string{}
	for _, t := range f.Answer {
		answer = append(answer, t.Value.String()+" in "+claim(t.Claim))
	}
	narrowings := []string{}
	for _, d := range f.Narrowings {
		narrower := "own guard"
		if d.Selector != "" {
			narrower = "selector " + d.Selector
		}
		narrowings = append(narrowings, fmt.Sprintf("%s in %s by %s", d.Value.String(), claim(d.Claim), narrower))
	}
	if f.Kind == model.PlainFunction && len(narrowings) == 0 {
		return
	}
	p.reportHead("function", f.Node, fmt.Sprintf("%s %s; answer [%s]; narrowings [%s]", f.Kind, f.Name, strings.Join(answer, ", "), strings.Join(narrowings, ", ")))
}

func (p *probe) guard(kind string, g model.Guard) {
	p.report(kind, g.Test.Node, fmt.Sprintf("%s on %s; holds %s; whole %s; fallback %q; work %d", kind, g.Test.Value.String(), claim(g.Claim), yes(g.Whole), g.Shown, len(g.Work)))
	if len(g.Work) != 1 {
		return
	}
	call := model.Unwrap(g.Work[0])
	if call.Kind != ast.KindCallExpression {
		return
	}
	for _, argument := range call.Arguments() {
		if !p.a.ValueOf(argument).Same(g.Test.Value) {
			continue
		}
		b, ok := p.a.BoundaryOf(call, argument)
		if !ok {
			continue
		}
		caller := g.Claim
		if held, ok := p.a.Held(g.Test.Value.Node); ok {
			caller = caller.Under(held)
		}
		rechecks := []string{}
		for _, e := range p.a.Rechecks(b, g.Test, caller) {
			rechecks = append(rechecks, fmt.Sprintf("%s fallback %q", claim(e.Claim), e.Shown))
		}
		p.report("boundary", argument, fmt.Sprintf("boundary into %s of %s; keeps %s; rechecks [%s]", model.Text(b.Parameter.Name(), 30), model.Text(call.Expression(), 60), yes(p.a.Keeps(b, g.Test)), strings.Join(rechecks, ", ")))
	}
}

// indexed renders values relative to parameters, by position, with $ for the parameter.
func indexed(m map[int][]model.Value) string {
	parts := []string{}
	for _, index := range slices.Sorted(maps.Keys(m)) {
		texts := []string{}
		for _, v := range m[index] {
			text := strings.Join(append([]string{"$"}, v.Path...), ".")
			if v.Partial {
				text = "part of " + text
			}
			texts = append(texts, text)
		}
		parts = append(parts, fmt.Sprintf("%d: [%s]", index, strings.Join(texts, ", ")))
	}
	return strings.Join(parts, ", ")
}

func (p *probe) flow(fn *ast.Node) {
	f := p.a.Flow(fn)
	if f == nil || len(f.Rejections) == 0 && len(f.Calls) == 0 && len(f.Results) == 0 {
		return
	}
	checks := []string{}
	for _, c := range f.Rejections {
		owned := ""
		if c.Owned {
			owned = " owned"
		}
		checks = append(checks, fmt.Sprintf("%s checks %s reads %s%s", model.Text(c.Node, 40), values(c.Checked), values(c.Read), owned))
		p.report("rejection", c.Node, fmt.Sprintf("rejection; on %s reads %s%s", values(c.Checked), values(c.Read), owned))
	}
	calls := []string{}
	for _, c := range f.Calls {
		arguments := []string{}
		for _, a := range c.Arguments {
			arguments = append(arguments, values(a))
		}
		thrown := ""
		if c.Thrown {
			thrown = " thrown"
		}
		if c.Discarded {
			thrown += " discarded"
		}
		calls = append(calls, fmt.Sprintf("%s with %s after %d rejections%s", model.Text(c.Node, 40), strings.Join(arguments, " "), len(c.Rejections), thrown))
	}
	carried := []string{}
	for _, index := range slices.Sorted(maps.Keys(f.Carried)) {
		carried = append(carried, fmt.Sprint(index))
	}
	p.reportHead("flow", fn, fmt.Sprintf("flow; rejections [%s]; calls [%s]; results %s; carried [%s]; rejected {%s}; read {%s}",
		strings.Join(checks, " / "), strings.Join(calls, " / "), values(f.Results), strings.Join(carried, ", "), indexed(f.Checked), indexed(f.Read)))
}

func (p *probe) contract(fn *ast.Node) {
	c := p.a.PredicateContractOf(fn)
	if c == nil {
		return
	}
	for _, r := range c.Restrictions {
		p.report("contract", r.Node, fmt.Sprintf("restriction on %s rejects %s of target %s", model.Text(r.Subject, 40), strings.TrimPrefix(r.Rejected, "s:"), p.ctx.TypeChecker.TypeToString(c.Target)))
	}
}

func (p *probe) result(fn *ast.Node) {
	if !p.a.StringResult(fn) {
		return
	}
	returned := "other"
	if values, ok := p.a.Returned(fn); ok {
		returned = "[" + strings.Join(values, ", ") + "]"
	}
	calls, complete := p.a.Callers(fn)
	compared := 0
	for _, call := range calls {
		if p.a.ResultCompared(call) {
			compared++
		}
	}
	p.report("result", fn.Type(), fmt.Sprintf("result string; returned %s; callers %d, complete %s, compared %d", returned, len(calls), yes(complete), compared))
}

func (p *probe) callers(fn *ast.Node) {
	parameters := slices.DeleteFunc(slices.Clone(fn.Parameters()), ast.IsThisParameter)
	for index, parameter := range parameters {
		compared := p.a.LiteralComparisons(fn, parameter)
		if len(compared) == 0 {
			continue
		}
		calls, complete := p.a.Callers(fn)
		passed := "other"
		if values, widest, ok := p.a.Passed(calls, index); ok {
			passed = fmt.Sprintf("[%s], widest %d", strings.Join(values, ", "), widest)
		}
		p.report("callers", parameter, fmt.Sprintf("callers %d, complete %s; parameter %s, string %s, compared %d; passed %s",
			len(calls), yes(complete), parameter.Name().Text(), yes(p.a.StringParameter(parameter)), len(compared), passed))
	}
}

func (p *probe) owner(n *ast.Node) {
	if n.Kind != ast.KindPropertySignature && n.Kind != ast.KindPropertyDeclaration {
		return
	}
	owner := "none"
	if symbol := p.a.MemberOwner(n); symbol != nil {
		owner = symbol.Name
	}
	p.report("owner", n.Name(), "owner "+owner)
}

func (p *probe) optional(fn *ast.Node) {
	optional, returns, ok := p.a.OptionalSettings(fn)
	if !ok {
		return
	}
	names := []string{}
	for _, property := range optional {
		names = append(names, property.Name)
	}
	literals := []string{}
	for _, literal := range returns {
		marks := []string{}
		for i, setting := range literal {
			marks = append(marks, []string{"!", "", "?"}[setting]+optional[i].Name)
		}
		literals = append(literals, strings.Join(marks, " "))
	}
	p.reportHead("optional", fn, fmt.Sprintf("optional [%s]; returns [%s]", strings.Join(names, ", "), strings.Join(literals, " / ")))
}

func (p *probe) left(n *ast.Node) {
	if !p.kinds["left"] {
		return
	}
	names := []string{}
	for _, l := range p.a.LeftValues(n) {
		targets := []string{}
		for _, w := range l.Writes {
			targets = append(targets, model.Text(w.Target, 30))
		}
		names = append(names, fmt.Sprintf("%s (%s)", l.Value, strings.Join(targets, ", ")))
	}
	if len(names) > 0 {
		p.report("left", model.DecisionCondition(n), "left ["+strings.Join(names, "; ")+"]")
	}
}

func (p *probe) write(n *ast.Node) {
	if !p.kinds["write"] {
		return
	}
	for _, w := range model.WritesAt(n) {
		value := "unnamed"
		if v, ok := p.a.WriteValue(w); ok {
			value = v.String()
		}
		source := ""
		if w.Source != nil {
			source = " = " + model.Text(w.Source, 30)
		}
		p.report("write", w.Target, fmt.Sprintf("write %s %s%s; discarded %t", []string{"assignment", "update", "mutation"}[w.Kind], value, source, w.Discarded()))
	}
}

func (p *probe) merge(n *ast.Node) {
	if !p.kinds["merge"] {
		return
	}
	merge, ok := p.a.MergeOf(n)
	if !ok {
		return
	}
	values := p.a.Defined(merge)
	if len(values) == 0 {
		return
	}
	arms := []string{}
	for i, arm := range merge.Arms {
		label := "no branch"
		if arm.Branch != nil {
			label = model.Text(arm.Branch, 20)
		}
		parts := []string{}
		for _, v := range values {
			phi, _ := p.a.PhiOf(merge, v)
			missing := ""
			if p.a.MissingOn(arm, phi.Reference) {
				missing = " (missing on entry)"
			}
			parts = append(parts, fmt.Sprintf("%s: %s%s", v, p.a.InputProvenance(merge, phi, i), missing))
		}
		arms = append(arms, fmt.Sprintf("%s (%s)", label, strings.Join(parts, ", ")))
	}
	description := "merge [" + strings.Join(arms, "; ") + "]"
	carried := []string{}
	for _, v := range values {
		if phi, _ := p.a.PhiOf(merge, v); phi.Carried {
			carried = append(carried, v.String())
		}
	}
	if len(carried) > 0 {
		description += "; carried " + strings.Join(carried, ", ")
	}
	p.report("merge", model.DecisionCondition(n), description)
}

func (p *probe) effect(n *ast.Node) {
	if !p.kinds["effect"] {
		return
	}
	for _, e := range p.a.EffectsAt(n) {
		description := fmt.Sprintf("effect %s on %s", e.Kind, e.Receiver)
		if e.Key != nil {
			description += " at " + model.Text(e.Key, 20)
		}
		if e.Stored != nil {
			description += " of " + model.Text(e.Stored, 20)
		}
		carried := []string{}
		for _, c := range e.Carried {
			if c != e.Stored {
				carried = append(carried, model.Text(c, 20))
			}
		}
		if len(carried) > 0 {
			description += " carrying " + strings.Join(carried, ", ")
		}
		p.report("effect", n, description)
	}
}

func (p *probe) summary(fn *ast.Node) {
	if !p.kinds["summary"] {
		return
	}
	anchor := func(a model.Anchor) string {
		root := "this"
		if a.Parameter >= 0 {
			root = model.Text(fn.Parameters()[a.Parameter].Name(), 20)
		}
		return strings.Join(append([]string{root}, a.Path...), ".")
	}
	effects := []string{}
	summary := p.a.Summary(fn)
	for _, e := range summary.Effects {
		text := fmt.Sprintf("%s %s", e.Kind, anchor(e.Target))
		if e.Key != nil {
			text += " at " + anchor(*e.Key)
		}
		if e.Stored != nil {
			text += " of " + anchor(*e.Stored)
		}
		carried := []string{}
		for _, c := range e.Carried {
			carried = append(carried, anchor(model.Anchor{Parameter: c}))
		}
		if len(carried) > 0 {
			text += " carrying " + strings.Join(carried, ", ")
		}
		effects = append(effects, text)
	}
	reads := []string{}
	for _, r := range summary.Reads {
		text := anchor(r.Target)
		if r.Key != nil {
			text += "[" + anchor(*r.Key) + "]"
		}
		if r.Size {
			text += " size"
		}
		if !slices.Contains(reads, text) {
			reads = append(reads, text)
		}
	}
	escapes := []string{}
	for _, e := range summary.Escapes {
		escapes = append(escapes, anchor(model.Anchor{Parameter: e}))
	}
	if len(effects) > 0 || len(reads) > 0 || len(escapes) > 0 || summary.Opaque || summary.Throws || summary.Fresh || len(summary.Guarantees) > 0 {
		description := "summary [" + strings.Join(effects, "; ") + "]; reads [" + strings.Join(reads, ", ") + "]"
		if len(escapes) > 0 {
			description += "; escapes [" + strings.Join(escapes, ", ") + "]"
		}
		if summary.Opaque {
			description += "; opaque"
		}
		if summary.Throws {
			description += "; throws"
		}
		if summary.Fresh {
			description += "; fresh"
		}
		for _, g := range summary.Guarantees {
			held := fmt.Sprintf("size of %s at least %d", anchor(g.Container), g.Minimum)
			if g.Key != nil {
				held = fmt.Sprintf("%s holds %s", anchor(g.Container), anchor(*g.Key))
			}
			description += "; guarantees " + held
		}
		p.reportHead("summary", fn, description)
	}
}

func (p *probe) overwritten(fn *ast.Node) {
	if !p.kinds["overwritten"] {
		return
	}
	for _, o := range p.a.OverwrittenIn(fn) {
		fills := []string{}
		for _, w := range o.Fills {
			fills = append(fills, model.Text(w.Node, 30))
		}
		place := o.Store.Receiver.String()
		if o.Field != nil {
			place = o.Field.String()
		}
		keys := []string{}
		for _, k := range o.Keys {
			keys = append(keys, model.SourceText(k))
		}
		kind := "store"
		if o.Reserves() {
			kind = "placeholder"
		}
		description := fmt.Sprintf("overwritten %s %s in %s", kind, model.Text(o.Store.Stored, 20), place)
		if len(keys) > 0 {
			description += " at " + strings.Join(keys, ", ")
		}
		p.report("overwritten", o.Store.Node, description+", filled by "+strings.Join(fills, "; "))
	}
}

func (p *probe) unaddressed(fn *ast.Node) {
	if !p.kinds["unaddressed"] {
		return
	}
	for _, k := range p.a.UnaddressedKeys(fn) {
		p.report("unaddressed", k.Entry.Node, fmt.Sprintf("unaddressed %s key from %s", k.Container, model.SourceText(k.Origin)))
	}
}

func (p *probe) scan(fn *ast.Node) {
	if !p.kinds["scan"] {
		return
	}
	for _, s := range p.a.ScansIn(fn) {
		carried := []string{}
		for _, c := range s.Carried {
			carried = append(carried, c.Name)
		}
		emits := []string{}
		for _, e := range s.Emits {
			emits = append(emits, e.Receiver.String())
		}
		description := fmt.Sprintf("scan carrying %s into %s", strings.Join(carried, ", "), strings.Join(emits, ", "))
		if len(s.Computed) < len(s.Carried) {
			computed := []string{}
			for _, c := range s.Computed {
				computed = append(computed, c.Name)
			}
			description += " from " + strings.Join(computed, ", ")
		}
		if len(s.Counters) > 0 {
			counters := []string{}
			for _, c := range s.Counters {
				counters = append(counters, c.Name)
			}
			description += "; counting " + strings.Join(counters, ", ")
		}
		if len(s.Other) > 0 {
			other := []string{}
			for _, n := range s.Other {
				other = append(other, model.Text(n, 30))
			}
			description += "; also " + strings.Join(other, ", ")
		}
		p.report("scan", s.Loop, description)
	}
}

func (p *probe) buffer(fn *ast.Node) {
	if !p.kinds["buffer"] {
		return
	}
	for _, b := range p.a.Buffers(fn) {
		for _, e := range b.Entries {
			state := "unsettled"
			if e.Settled {
				state = "settled"
			}
			keys := []string{}
			for _, k := range e.Keys {
				keys = append(keys, model.SourceText(k))
			}
			description := fmt.Sprintf("%s entry of %s", state, b.Contents.Container)
			if len(keys) > 0 {
				description += " at " + strings.Join(keys, ", ")
			}
			iterated, _, _ := model.DrainParts(b.Drain)
			description += ", drained by " + model.Text(iterated, 30)
			if len(e.Ordered) > 0 {
				ordered := []string{}
				for _, n := range e.Ordered {
					ordered = append(ordered, model.Text(n, 30))
				}
				description += "; ordered with " + strings.Join(ordered, ", ")
			}
			if len(e.Exposed) > 0 {
				exposed := []string{}
				for _, n := range e.Exposed {
					exposed = append(exposed, model.Text(n, 30))
				}
				description += "; exposed to " + strings.Join(exposed, ", ")
			}
			p.report("buffer", e.Entry.Node, description)
		}
	}
}

func (p *probe) backing(n *ast.Node) {
	if !p.kinds["backing"] || n.Kind != ast.KindNonNullExpression {
		return
	}
	if b, ok := p.a.BackingOf(n); ok {
		kind := "condition"
		if b.Guard {
			kind = "guard"
		}
		p.report("backing", n, fmt.Sprintf("backing of %s by %s %s", b.Container, kind, model.Text(b.Check, 40)))
	}
}

func (p *probe) filter(n *ast.Node) {
	if !p.kinds["filter"] || n.Kind != ast.KindForOfStatement && n.Kind != ast.KindCallExpression {
		return
	}
	for _, f := range p.a.Filters(n) {
		description := "filter " + model.Text(f.Test, 40)
		if len(f.Exposed) > 0 {
			exposed := []string{}
			for _, e := range f.Exposed {
				exposed = append(exposed, model.Text(e, 30))
			}
			description += "; exposed to " + strings.Join(exposed, ", ")
		}
		p.report("filter", f.Guard, description)
	}
}

func (p *probe) defaulted(n *ast.Node) {
	if !p.kinds["default"] {
		return
	}
	if d, ok := p.a.DefaultOf(n); ok {
		p.report("default", n, fmt.Sprintf("default of %s to %s, owned by %s, inside %s", d.Name, model.Text(d.Value, 20), d.Owner.Name, yes(d.Inside)))
	}
}

func (p *probe) derivation(n *ast.Node) {
	if !p.kinds["derivation"] {
		return
	}
	d, ok := p.a.DerivationOf(n)
	if !ok {
		return
	}
	readers := map[*ast.Node]bool{}
	files := map[*ast.SourceFile]bool{}
	for _, other := range p.a.DerivationsLike(d) {
		readers[other.Reader] = true
		files[ast.GetSourceFileOfNode(other.Node)] = true
	}
	p.report("derivation", n, fmt.Sprintf("derivation by %s of %s.%s, %d readers in %d files", model.Text(n.Expression(), 30), d.Owner.Name, d.Property.Name().Text(), len(readers), len(files)))
}

func (p *probe) placement(n *ast.Node) {
	if p.kinds["homeless"] {
		if h, ok := p.a.HomelessOf(n); ok {
			p.report("homeless", h.Name, fmt.Sprintf("homeless %s %s, %s %s, unpacked %s", h.Grouping, model.Text(h.Name, 30), h.Home.Kind, h.Home.Type.Name, yes(h.Home.Unpacked)))
		}
	}
	if p.kinds["step"] {
		if s, ok := p.a.PrivateStepOf(n); ok {
			home := ""
			if s.Home.Kind == model.InlineHome {
				home = "inline into constructor"
				if name := s.Home.Caller.Name(); name != nil {
					home = "inline into " + model.Text(name, 30)
				}
			} else {
				home = fmt.Sprintf("%s %s through %s", s.Home.Kind, s.Home.Type.Name, model.Text(s.Field.Name(), 30))
			}
			p.report("step", n.Name(), fmt.Sprintf("step %s, %d calls, %s", model.Text(n.Name(), 30), len(s.Calls), home))
		}
	}
}

func (p *probe) ownKey(n *ast.Node) {
	if !p.kinds["ownkey"] {
		return
	}
	if o, ok := p.a.OwnKeyOf(n); ok {
		calls := []string{}
		for _, c := range o.Calls {
			calls = append(calls, model.Text(c, 30))
		}
		p.report("ownkey", n, fmt.Sprintf("own key %s of %s in %s given by %s", o.Key.Name, o.Value.Name, o.Container, strings.Join(calls, ", ")))
	}
}

func (p *probe) local(n *ast.Node) {
	if !p.kinds["local"] || n.Kind != ast.KindVariableDeclaration && n.Kind != ast.KindBindingElement || n.Name() == nil || n.Name().Kind != ast.KindIdentifier {
		return
	}
	fn := n.Parent
	for fn != nil && !ast.IsFunctionLike(fn) {
		fn = fn.Parent
	}
	if fn != nil && p.a.Local(n.Symbol(), fn) {
		p.report("local", n.Name(), "local "+n.Name().Text())
	}
}

// origin reports the origins of the argument of each call to a function named origin, a test helper.
func (p *probe) origin(n *ast.Node) {
	if !p.kinds["origin"] || n.Kind != ast.KindCallExpression || len(n.Arguments()) != 1 {
		return
	}
	if callee := n.Expression(); callee.Kind != ast.KindIdentifier || callee.Text() != "origin" {
		return
	}
	found := []string{}
	for _, o := range p.a.OriginsOf(n.Arguments()[0]) {
		found = append(found, model.SourceText(o))
	}
	p.report("origin", n, "origin ["+strings.Join(found, "; ")+"]")
}

func (p *probe) ending(n *ast.Node) {
	if !p.kinds["ending"] {
		return
	}
	switch n.Kind {
	case ast.KindIfStatement, ast.KindSwitchStatement, ast.KindLabeledStatement, ast.KindTryStatement, ast.KindForStatement,
		ast.KindForInStatement, ast.KindForOfStatement, ast.KindWhileStatement, ast.KindDoStatement:
		p.report("ending", n, "ending "+p.a.EndingText(n))
	}
}

func (p *probe) run() {
	file := model.Build(p.a)
	for _, d := range file.Decisions {
		p.decision(d)
	}
	for _, f := range file.Functions {
		p.function(f)
	}
	for _, g := range file.Gates {
		p.report("gate", g.Selector.Node, fmt.Sprintf("gate %s -> %s", g.Names[0], g.Names[1]))
	}
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if ast.IsExpression(n) {
			p.site(n)
			p.test(n)
		} else if n.Kind == ast.KindCaseClause {
			p.site(n)
		}
		p.owner(n)
		if n.Kind == ast.KindIfStatement || n.Kind == ast.KindSwitchStatement || n.Kind == ast.KindExpressionStatement {
			p.left(n)
			p.merge(n)
		}
		p.effect(n)
		p.backing(n)
		p.filter(n)
		p.defaulted(n)
		p.derivation(n)
		p.ownKey(n)
		p.local(n)
		p.origin(n)
		p.write(n)
		p.ending(n)
		if n.Kind == ast.KindConditionalExpression || n.Kind == ast.KindBinaryExpression {
			for _, g := range p.a.Guards(n) {
				p.guard("guard", g)
			}
		}
		if ast.IsFunctionLike(n) && n.Body() != nil {
			for _, g := range p.a.Entries(n) {
				p.guard("entry", g)
			}
			p.flow(n)
			p.summary(n)
			p.overwritten(n)
			p.unaddressed(n)
			p.scan(n)
			p.buffer(n)
			p.contract(n)
			p.callers(n)
			p.result(n)
			p.optional(n)
			p.placement(n)
		}
		n.ForEachChild(walk)
		return false
	}
	walk(p.ctx.SourceFile.AsNode())
}

// Rule reports the decision model's facts about a file as diagnostics, so they can be reviewed on fixtures and real
// programs. It is test-only and never shipped.
var Rule = rule.Rule{
	Name: "aexlint/model-facts",
	Run: func(ctx rule.RuleContext, options any) rule.RuleListeners {
		(&probe{ctx: ctx, a: model.NewAnalyzer(ctx), places: model.NewPlaces(ctx), kinds: selected(options)}).run()
		return rule.RuleListeners{}
	},
}
