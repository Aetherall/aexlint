package model

import (
	"slices"

	"github.com/microsoft/typescript-go/shim/ast"
	"github.com/microsoft/typescript-go/shim/checker"
	"github.com/microsoft/typescript-go/shim/compiler"
	"github.com/typescript-eslint/tsgolint/internal/utils"
)

// HomeKind is how a function's knowledge reaches its home: moved to a type whose members it reads, as a factory on a
// type it builds, into a collaborator it works with, moved to the command whose result it reads, or inlined into its
// only caller.
type HomeKind string

const (
	MoveHome         HomeKind = "move"
	FactoryHome      HomeKind = "factory"
	CollaboratorHome HomeKind = "collaborator"
	CommandHome      HomeKind = "command"
	InlineHome       HomeKind = "inline"
)

// Home is where a function belongs: Type for a move, a factory or a collaborator, Caller, a class member, for an
// inline. Unpacked tells that the home comes from callers passing fields of one value rather than from the body.
type Home struct {
	Kind     HomeKind
	Type     *ast.Symbol
	Caller   *ast.Node
	Unpacked bool
}

// Grouping is how a homeless function is held: free in a module or namespace, grouped as a member of a static-only
// class or an object of functions, or a private method using no instance state.
type Grouping string

const (
	FreeGrouping    Grouping = "free"
	GroupedGrouping Grouping = "grouped"
	PrivateGrouping Grouping = "private"
)

// Homeless is a function that encodes knowledge of a project type without living on it (see the glossary): Function
// is the function, Name the name it is declared under, and Home where it belongs.
type Homeless struct {
	Function *ast.Node
	Name     *ast.Node
	Grouping Grouping
	Home     Home
}

// PrivateStep is a private method that hides a step of its class (see the glossary): Calls are its call sites, Field
// the injected field it works through for a collaborator home, and Home where it belongs.
type PrivateStep struct {
	Method *ast.Node
	Calls  []*ast.Node
	Field  *ast.Node
	Home   Home
}

// bodyReads is what a function reads of project types: Reads counts the reads of each type's instance members, apart
// from collaborators, in order of first read; ParameterReads counts those whose receiver is rooted at a parameter;
// Calls counts the calls of each collaborator's members; Commands counts the project classes constructed as an
// argument of such a call whose result is used.
type bodyReads struct {
	Reads          counts
	ParameterReads counts
	Calls          counts
	Commands       counts
}

type counts struct {
	order []*ast.Symbol
	by    map[*ast.Symbol]int
}

func (c *counts) add(symbol *ast.Symbol) {
	if c.by == nil {
		c.by = map[*ast.Symbol]int{}
	}
	if c.by[symbol] == 0 {
		c.order = append(c.order, symbol)
	}
	c.by[symbol]++
}

// top returns the symbol counted most, the first counted among ties, or nil.
func (c counts) top() *ast.Symbol {
	var best *ast.Symbol
	for _, symbol := range c.order {
		if best == nil || c.by[symbol] > c.by[best] {
			best = symbol
		}
	}
	return best
}

// declarationName returns the name a function is declared under: its own, or that of the variable, property or object
// member it initializes.
func declarationName(fn *ast.Node) *ast.Node {
	switch fn.Kind {
	case ast.KindFunctionDeclaration, ast.KindMethodDeclaration:
		return fn.Name()
	case ast.KindArrowFunction, ast.KindFunctionExpression:
		switch fn.Parent.Kind {
		case ast.KindVariableDeclaration, ast.KindPropertyDeclaration, ast.KindPropertyAssignment:
			if fn.Parent.Initializer() == fn {
				return fn.Parent.Name()
			}
		}
	}
	return nil
}

// moduleLevel reports whether a statement is written directly in a module, a script or a namespace.
func moduleLevel(statement *ast.Node) bool {
	return statement != nil && (statement.Parent.Kind == ast.KindSourceFile || statement.Parent.Kind == ast.KindModuleBlock)
}

// privateMember reports whether a class member is private, by modifier or by a private name.
func privateMember(member *ast.Node) bool {
	return ast.HasSyntacticModifier(member, ast.ModifierFlagsPrivate) || member.Name() != nil && member.Name().Kind == ast.KindPrivateIdentifier
}

// staticOnly reports whether a class groups functions by name: it extends and implements nothing, and every member is
// static, apart from a constructor taking no parameters.
func staticOnly(class *ast.Node) bool {
	if ast.GetHeritageClause(class, ast.KindExtendsKeyword) != nil || ast.GetHeritageClause(class, ast.KindImplementsKeyword) != nil {
		return false
	}
	members := 0
	for _, member := range class.Members() {
		switch {
		case member.Kind == ast.KindSemicolonClassElement:
		case member.Kind == ast.KindConstructor && len(member.Parameters()) == 0:
		case ast.HasSyntacticModifier(member, ast.ModifierFlagsStatic):
			members++
		default:
			return false
		}
	}
	return members > 0
}

// functionGroup reports whether an object literal is an object of functions held by a module-level variable: every
// property is a method or a function.
func functionGroup(object *ast.Node) bool {
	holder := object
	for holder.Parent != nil && Unwrap(holder.Parent) == object {
		holder = holder.Parent
	}
	declaration := holder.Parent
	if declaration == nil || declaration.Kind != ast.KindVariableDeclaration || declaration.Initializer() != holder || !moduleLevel(declaration.Parent.Parent) {
		return false
	}
	properties := object.Properties()
	for _, property := range properties {
		switch property.Kind {
		case ast.KindMethodDeclaration:
		case ast.KindPropertyAssignment:
			if value := property.Initializer(); value.Kind != ast.KindArrowFunction && value.Kind != ast.KindFunctionExpression {
				return false
			}
		default:
			return false
		}
	}
	return len(properties) > 0
}

// grouping returns how fn is held when it may be homeless, or "".
func (m *Analyzer) grouping(fn *ast.Node) Grouping {
	if fn.Body() == nil || declarationName(fn) == nil {
		return ""
	}
	holder := fn
	if fn.Kind == ast.KindArrowFunction || fn.Kind == ast.KindFunctionExpression {
		holder = fn.Parent
	}
	switch {
	case holder.Kind == ast.KindFunctionDeclaration:
		if moduleLevel(holder) {
			return FreeGrouping
		}
	case holder.Kind == ast.KindVariableDeclaration:
		if holder.Parent.Parent.Kind == ast.KindVariableStatement && moduleLevel(holder.Parent.Parent) {
			return FreeGrouping
		}
	case ast.IsClassLike(holder.Parent):
		if holder.Kind == ast.KindMethodDeclaration && privateMember(holder) && !usesThis(fn) {
			return PrivateGrouping
		}
		if ast.HasSyntacticModifier(holder, ast.ModifierFlagsStatic) && staticOnly(holder.Parent) {
			return GroupedGrouping
		}
	case holder.Parent.Kind == ast.KindObjectLiteralExpression:
		if functionGroup(holder.Parent) {
			return GroupedGrouping
		}
	}
	return ""
}

// nestedMember reports whether a node is a member of a class: met in a function's body, it belongs to a class declared
// there, which has its own this and is itself the home of what its members read, so it is not the function's work. The
// class's name, decorators and heritage expressions are evaluated by the function and stay its work, as do arrow
// functions, nested function declarations and expressions, and the methods of object literals: none of them is a
// home, since an object literal has no named type to hold knowledge and an object of functions groups code by name.
func nestedMember(n *ast.Node) bool {
	return n.Parent != nil && ast.IsClassLike(n.Parent) && ast.IsClassElement(n)
}

// classWork returns whether a node met in fn's body is the work of a class declared there rather than fn's (see
// nestedMember): a member of such a class, or the declaration of a local function (a function declaration, or a
// variable initialized with an arrow function or function expression) that only that work runs, every reference to it
// being in a class member or in another such local function. A local function fn calls itself, or never refers to,
// stays fn's work.
func (m *Analyzer) classWork(fn *ast.Node) func(*ast.Node) bool {
	locals := map[*ast.Symbol]*ast.Node{}
	declarations := map[*ast.Node]*ast.Symbol{}
	names := map[string]bool{}
	var collect func(*ast.Node) bool
	collect = func(n *ast.Node) bool {
		if nestedMember(n) {
			return false
		}
		declared := n.Kind == ast.KindFunctionDeclaration && n.Name() != nil
		if n.Kind == ast.KindVariableDeclaration && n.Name().Kind == ast.KindIdentifier {
			if initializer := n.Initializer(); initializer != nil {
				initializer = Unwrap(initializer)
				declared = initializer.Kind == ast.KindArrowFunction || initializer.Kind == ast.KindFunctionExpression
			}
		}
		if declared && n.Symbol() != nil {
			locals[n.Symbol()] = n
			declarations[n] = n.Symbol()
			names[n.Name().Text()] = true
		}
		n.ForEachChild(collect)
		return false
	}
	fn.Body().ForEachChild(collect)
	if len(locals) == 0 {
		return nestedMember
	}
	tc := m.ctx.TypeChecker
	body := fn.Body()
	inClass := map[*ast.Symbol]bool{}
	from := map[*ast.Symbol][]*ast.Symbol{}
	byFn := map[*ast.Symbol]bool{}
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if n.Kind == ast.KindIdentifier && names[n.Text()] {
			if symbol := tc.GetSymbolAtLocation(n); symbol != nil && locals[symbol] != nil && locals[symbol].Name() != n {
				context := (*ast.Symbol)(nil)
				member, self := false, false
				for a := n.Parent; a != nil && a != body; a = a.Parent {
					if nestedMember(a) {
						member = true
						break
					}
					if local, ok := declarations[a]; ok {
						self = local == symbol
						context = local
						break
					}
				}
				switch {
				case self:
				case member:
					inClass[symbol] = true
				case context != nil:
					from[symbol] = append(from[symbol], context)
				default:
					byFn[symbol] = true
				}
			}
		}
		n.ForEachChild(walk)
		return false
	}
	body.ForEachChild(walk)
	only := map[*ast.Symbol]bool{}
	for symbol := range locals {
		only[symbol] = !byFn[symbol] && (inClass[symbol] || len(from[symbol]) > 0)
	}
	for changed := true; changed; {
		changed = false
		for symbol, ok := range only {
			if ok && slices.ContainsFunc(from[symbol], func(caller *ast.Symbol) bool { return !only[caller] }) {
				only[symbol] = false
				changed = true
			}
		}
	}
	return func(n *ast.Node) bool {
		if nestedMember(n) {
			return true
		}
		symbol, ok := declarations[n]
		return ok && only[symbol]
	}
}

// usesThis reports whether a function uses this or super of its own, in its body or the arrow functions it declares.
func usesThis(fn *ast.Node) bool {
	found := false
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if nestedMember(n) {
			return false
		}
		if (n.Kind == ast.KindThisKeyword || n.Kind == ast.KindSuperKeyword) && ast.GetThisContainer(n, false, false) == fn {
			found = true
		}
		return found || n.ForEachChild(walk)
	}
	fn.Body().ForEachChild(walk)
	return found
}

// TypeOwner returns the established project owner naming a type without null and undefined: a class, or the alias or
// interface it is declared by (see Owner), or nil for other types, any, unknown and never.
func (m *Analyzer) TypeOwner(t *checker.Type) *ast.Symbol {
	if t == nil {
		return nil
	}
	tc := m.ctx.TypeChecker
	generic := t.Flags()&checker.TypeFlagsInstantiable != 0
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range t.Types() {
			generic = generic || member.Flags()&checker.TypeFlagsInstantiable != 0
		}
	}
	if generic {
		if constraint := checker.Checker_getBaseConstraintOfType(tc, t); constraint != nil {
			t = constraint
		}
	}
	t = tc.GetNonNullableType(t)
	if t.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsNever|checker.TypeFlagsInstantiable) != 0 {
		return nil
	}
	t = m.mappedFrom(t)
	if symbol := t.Symbol(); symbol != nil && symbol.Flags&ast.SymbolFlagsClass != 0 {
		return m.established(symbol)
	}
	if symbol := m.established(m.ownerFromSymbol(t.Alias().Symbol(), map[*ast.Symbol]bool{})); symbol != nil {
		return symbol
	}
	if alias := t.Alias().Symbol(); alias != nil && alias.Flags&ast.SymbolFlagsTypeAlias != 0 && m.established(alias) != nil {
		return alias
	}
	return m.established(m.ownerFromSymbol(t.Symbol(), map[*ast.Symbol]bool{}))
}

// aliasOwner returns the project type alias a variable or parameter is declared with, possibly with null or undefined,
// when the type it names has no owner of its own, as for an alias of a library type function such as InstanceType.
func (m *Analyzer) aliasOwner(n *ast.Node) *ast.Symbol {
	if n = Unwrap(n); n.Kind != ast.KindIdentifier {
		return nil
	}
	tc := m.ctx.TypeChecker
	symbol := tc.GetSymbolAtLocation(n)
	if symbol == nil || symbol.ValueDeclaration == nil {
		return nil
	}
	written := symbol.ValueDeclaration.Type()
	if written != nil && written.Kind == ast.KindUnionType {
		named := []*ast.Node{}
		for _, member := range written.AsUnionTypeNode().Types.Nodes {
			if member.Kind != ast.KindUndefinedKeyword && !(member.Kind == ast.KindLiteralType && member.AsLiteralTypeNode().Literal.Kind == ast.KindNullKeyword) {
				named = append(named, member)
			}
		}
		written = nil
		if len(named) == 1 {
			written = named[0]
		}
	}
	if written == nil || written.Kind != ast.KindTypeReference {
		return nil
	}
	alias := tc.GetSymbolAtLocation(written.AsTypeReferenceNode().TypeName)
	if alias == nil {
		return nil
	}
	alias = checker.SkipAlias(alias, tc)
	if alias.Flags&ast.SymbolFlagsTypeAlias == 0 {
		return nil
	}
	return m.established(alias)
}

// Collaborator reports whether a project owner only offers behaviour: every member others can reach is a method or a
// function, at least one, and every field it hides holds an object offering methods, such as another collaborator,
// rather than data. Its instances are services a function works with, not values it reads.
func (m *Analyzer) Collaborator(owner *ast.Symbol) bool {
	if result, ok := m.collaborators[owner]; ok {
		return result
	}
	tc := m.ctx.TypeChecker
	found := 0
	result := true
	for _, property := range tc.GetPropertiesOfType(tc.GetDeclaredTypeOfSymbol(owner)) {
		hidden := false
		for _, declaration := range property.Declarations {
			if declaration.Kind == ast.KindParameter || ast.IsClassElement(declaration) {
				hidden = hidden || privateMember(declaration) || ast.HasSyntacticModifier(declaration, ast.ModifierFlagsProtected)
			}
		}
		if hidden {
			if property.Flags&ast.SymbolFlagsMethod == 0 && m.typeKind(tc.GetTypeOfSymbol(property)) != behaviourParameter {
				result = false
				break
			}
			continue
		}
		found++
		if !m.behaviour(property) {
			result = false
			break
		}
	}
	result = result && found > 0
	if m.collaborators == nil {
		m.collaborators = map[*ast.Symbol]bool{}
	}
	m.collaborators[owner] = result
	return result
}

// behaviour reports whether a member is a method, or a property holding a function.
func (m *Analyzer) behaviour(property *ast.Symbol) bool {
	if property.Flags&ast.SymbolFlagsMethod != 0 {
		return true
	}
	tc := m.ctx.TypeChecker
	t := tc.GetNonNullableType(tc.GetTypeOfSymbol(property))
	return len(tc.GetSignaturesOfType(t, checker.SignatureKindCall)) > 0 && len(tc.GetPropertiesOfType(t)) == 0
}

// instanceMember reports whether every declaration of a member belongs to an instance: a property or method signature,
// or a class property, accessor or method that is not static, or a parameter property.
func instanceMember(symbol *ast.Symbol) bool {
	if symbol == nil || len(symbol.Declarations) == 0 {
		return false
	}
	for _, declaration := range symbol.Declarations {
		switch declaration.Kind {
		case ast.KindPropertySignature, ast.KindMethodSignature, ast.KindParameter:
		case ast.KindPropertyAssignment, ast.KindShorthandPropertyAssignment:
			if declaration.Parent.Kind != ast.KindObjectLiteralExpression {
				return false
			}
		case ast.KindPropertyDeclaration, ast.KindMethodDeclaration, ast.KindGetAccessor, ast.KindSetAccessor:
			if ast.HasSyntacticModifier(declaration, ast.ModifierFlagsStatic) || !ast.IsClassLike(declaration.Parent) && declaration.Parent.Kind != ast.KindObjectLiteralExpression {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// rootParameter reports whether an expression reads through property accesses from a parameter of fn.
func (m *Analyzer) rootParameter(n *ast.Node, fn *ast.Node) bool {
	return m.readParameter(n, fn) != nil
}

// readParameter returns the parameter of fn an expression reads through property and element accesses, or the parameter
// whose binding pattern declares the name it reads, or nil.
func (m *Analyzer) readParameter(n *ast.Node, fn *ast.Node) *ast.Node {
	for {
		n = Unwrap(n)
		if n.Kind != ast.KindPropertyAccessExpression && n.Kind != ast.KindElementAccessExpression {
			break
		}
		n = n.Expression()
	}
	if n.Kind != ast.KindIdentifier {
		return nil
	}
	symbol := m.ctx.TypeChecker.GetSymbolAtLocation(n)
	if symbol == nil || symbol.ValueDeclaration == nil {
		return nil
	}
	declaration := symbol.ValueDeclaration
	for declaration.Kind == ast.KindBindingElement {
		declaration = declaration.Parent.Parent
	}
	if declaration.Kind != ast.KindParameter || declaration.Parent != fn {
		return nil
	}
	return declaration
}

// used reports whether the value of an expression is used rather than discarded by an expression statement.
func used(n *ast.Node) bool {
	for n.Parent != nil && (Unwrap(n.Parent) != n.Parent || n.Parent.Kind == ast.KindAwaitExpression) {
		n = n.Parent
	}
	return n.Parent != nil && n.Parent.Kind != ast.KindExpressionStatement
}

// typeReads walks the parameters and body of fn, the functions it declares included, for what it reads of project types,
// leaving out reads of this.
func (m *Analyzer) typeReads(fn *ast.Node) bodyReads {
	tc := m.ctx.TypeChecker
	outside := m.classWork(fn)
	r := bodyReads{}
	read := func(owner *ast.Symbol, receiver *ast.Node) {
		r.Reads.add(owner)
		if receiver != nil && m.rootParameter(receiver, fn) {
			r.ParameterReads.add(owner)
		}
	}
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if ast.IsTypeNode(n) || outside(n) {
			return false
		}
		switch n.Kind {
		case ast.KindPropertyAccessExpression:
			receiver := Unwrap(n.Expression())
			if receiver.Kind == ast.KindThisKeyword || receiver.Kind == ast.KindSuperKeyword || !instanceMember(tc.GetSymbolAtLocation(n.Name())) {
				break
			}
			owner := m.Owner(receiver)
			if owner == nil {
				owner = m.TypeOwner(m.ReceiverType(receiver))
			}
			if owner == nil {
				owner = m.aliasOwner(receiver)
			}
			if owner == nil {
				break
			}
			if !m.Collaborator(owner) {
				read(owner, receiver)
				break
			}
			if call := n.Parent; call.Kind == ast.KindCallExpression && call.Expression() == n {
				r.Calls.add(owner)
				for _, argument := range call.Arguments() {
					if argument = Unwrap(argument); argument.Kind == ast.KindNewExpression && used(call) {
						if command := m.TypeOwner(tc.GetTypeAtLocation(argument)); command != nil && !m.Collaborator(command) {
							r.Commands.add(command)
						}
					}
				}
			}
		case ast.KindBindingElement:
			element := n.AsBindingElement()
			if n.Parent.Kind != ast.KindObjectBindingPattern || element.DotDotDotToken != nil {
				break
			}
			name := element.PropertyName
			if name == nil {
				name = n.Name()
			}
			object := tc.GetTypeAtLocation(n.Parent)
			if name.Kind != ast.KindIdentifier || object == nil {
				break
			}
			if !instanceMember(tc.GetPropertyOfType(tc.GetNonNullableType(object), name.Text())) {
				break
			}
			if owner := m.TypeOwner(object); owner != nil && !m.Collaborator(owner) {
				holder := n.Parent.Parent
				r.Reads.add(owner)
				if holder.Kind == ast.KindParameter && holder.Parent == fn {
					r.ParameterReads.add(owner)
				}
			}
		}
		n.ForEachChild(walk)
		return false
	}
	for _, parameter := range fn.Parameters() {
		walk(parameter.Name())
	}
	fn.Body().ForEachChild(walk)
	return r
}

// resultOwner returns the project owner of what fn returns, awaited, or nil.
func (m *Analyzer) resultOwner(fn *ast.Node) *ast.Symbol {
	tc := m.ctx.TypeChecker
	signature := tc.GetSignatureFromDeclaration(fn)
	if signature == nil {
		return nil
	}
	t := tc.GetReturnTypeOfSignature(signature)
	if awaited := checker.Checker_getAwaitedType(tc, t); awaited != nil {
		t = awaited
	}
	if m.typeKind(t) < dataParameter || len(tc.GetSignaturesOfType(tc.GetNonNullableType(t), checker.SignatureKindConstruct)) > 0 {
		return nil
	}
	return m.TypeOwner(t)
}

// parameterKind is how a function takes a parameter: a primitive, a function, plain data, or an object offering methods.
type parameterKind int

const (
	primitiveParameter parameterKind = iota
	callbackParameter
	dataParameter
	behaviourParameter
)

// libraryType reports whether a type's symbol is declared in the default library, as for arrays, maps and dates:
// values, whatever methods they offer. Declarations merged into it elsewhere, as typings augmenting Array, do not
// make it another type.
func (m *Analyzer) libraryType(t *checker.Type) bool {
	symbol := t.Symbol()
	return symbol != nil && slices.ContainsFunc(symbol.Declarations, func(declaration *ast.Node) bool {
		return utils.IsSourceFileDefaultLibrary(m.ctx.Program, ast.GetSourceFileOfNode(declaration))
	})
}

func (m *Analyzer) parameterKind(parameter *ast.Node) parameterKind {
	return m.typeKind(m.ctx.TypeChecker.GetTypeAtLocation(parameter.Name()))
}

func (m *Analyzer) typeKind(t *checker.Type) parameterKind {
	tc := m.ctx.TypeChecker
	if t == nil {
		return primitiveParameter
	}
	t = tc.GetNonNullableType(t)
	members := []*checker.Type{t}
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		members = t.Types()
	}
	kind := primitiveParameter
	for _, member := range members {
		if member.Flags()&(checker.TypeFlagsPrimitive|checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsNever) != 0 {
			continue
		}
		properties := tc.GetPropertiesOfType(member)
		if len(tc.GetSignaturesOfType(member, checker.SignatureKindCall)) > 0 && len(properties) == 0 {
			kind = max(kind, callbackParameter)
			continue
		}
		kind = max(kind, dataParameter)
		if m.libraryType(member) {
			continue
		}
		for _, property := range properties {
			if m.behaviour(property) {
				kind = behaviourParameter
			}
		}
	}
	return kind
}

// valueParameter reports whether fn uses a parameter as plain data: its type offers no methods, or it is an object
// offering methods whose type has a project owner that is not a collaborator and fn calls none of its methods.
func (m *Analyzer) valueParameter(parameter *ast.Node, fn *ast.Node) bool {
	switch m.parameterKind(parameter) {
	case dataParameter:
		return true
	case behaviourParameter:
		owner := m.TypeOwner(m.ctx.TypeChecker.GetTypeAtLocation(parameter.Name()))
		return owner != nil && !m.Collaborator(owner) && !m.callsMethodOf(parameter, fn)
	}
	return false
}

// callsMethodOf reports whether fn calls a method on a parameter: a call whose callee is a property of the parameter
// itself, as request.isDone().
func (m *Analyzer) callsMethodOf(parameter *ast.Node, fn *ast.Node) bool {
	outside := m.classWork(fn)
	if parameter.Name().Kind != ast.KindIdentifier {
		return false
	}
	tc := m.ctx.TypeChecker
	symbol := tc.GetSymbolAtLocation(parameter.Name())
	found := false
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if outside(n) {
			return false
		}
		if n.Kind == ast.KindCallExpression {
			if callee := Unwrap(n.Expression()); callee.Kind == ast.KindPropertyAccessExpression {
				if receiver := Unwrap(callee.Expression()); receiver.Kind == ast.KindIdentifier && tc.GetSymbolAtLocation(receiver) == symbol {
					found = true
				}
			}
		}
		return found || n.ForEachChild(walk)
	}
	fn.Body().ForEachChild(walk)
	return found
}

// collaboratorParameter reports whether a parameter's type is a project collaborator (see Collaborator), a type from
// outside the project that offers methods, or a union with no owner of its own whose project members are all
// collaborators.
func (m *Analyzer) collaboratorParameter(parameter *ast.Node) bool {
	tc := m.ctx.TypeChecker
	t := tc.GetTypeAtLocation(parameter.Name())
	if owner := m.TypeOwner(t); owner != nil {
		return m.Collaborator(owner)
	}
	if t = tc.GetNonNullableType(t); t.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range t.Types() {
			if owner := m.TypeOwner(member); owner != nil && !m.Collaborator(owner) {
				return false
			}
		}
	}
	return true
}

// composes reports whether fn builds services rather than a value: its result, awaited, is a service (see service) or
// a record of them, an object whose every property holds a service or a function, at least one a service, and with a
// union, each of its members is. Such a function is a composition root, wiring collaborators together: no type it reads
// or builds is a home for that.
func (m *Analyzer) composes(fn *ast.Node) bool {
	tc := m.ctx.TypeChecker
	signature := tc.GetSignatureFromDeclaration(fn)
	if signature == nil {
		return false
	}
	t := tc.GetReturnTypeOfSignature(signature)
	if awaited := checker.Checker_getAwaitedType(tc, t); awaited != nil {
		t = awaited
	}
	t = tc.GetNonNullableType(t)
	members := []*checker.Type{t}
	if t.Flags()&checker.TypeFlagsUnion != 0 {
		members = t.Types()
	}
	for _, member := range members {
		if m.service(member) {
			continue
		}
		if member.Flags()&checker.TypeFlagsObject == 0 || m.libraryType(member) {
			return false
		}
		services := 0
		for _, property := range tc.GetPropertiesOfType(member) {
			value := tc.GetNonNullableType(tc.GetTypeOfSymbol(property))
			switch {
			case m.service(value):
				services++
			case m.typeKind(value) != callbackParameter:
				return false
			}
		}
		if services == 0 {
			return false
		}
	}
	return true
}

// service reports whether a value of type t offers behaviour rather than data: a project collaborator, or an object
// offering methods whose type is declared outside the project and the default library.
func (m *Analyzer) service(t *checker.Type) bool {
	if owner := m.TypeOwner(t); owner != nil {
		return m.Collaborator(owner)
	}
	return m.typeKind(t) == behaviourParameter && !ProjectSymbol(m.ctx.TypeChecker.GetNonNullableType(t).Symbol())
}

// HomelessOf reads fn as a homeless function: a free function, a member of a static-only class or an object of
// functions, or a private method using no instance state, that reads or builds project types. Its home is, in order:
// the type whose primitive fields the callers unpacking a value into it pass (see unpacked); for one parameter used as
// plain data turned into another project type, a factory on the built type; the type
// whose instance members it reads most; the class of a command it constructs for a collaborator whose result it uses;
// the collaborator it calls most; and the type it builds. Wiring, whose parameters all offer methods and which returns
// no project value, composition roots (see composes), and functions reading, building and unpacking nothing, are not
// homeless.
func (m *Analyzer) HomelessOf(fn *ast.Node) (Homeless, bool) {
	grouping := m.grouping(fn)
	if grouping == "" {
		return Homeless{}, false
	}
	found := Homeless{Function: fn, Name: declarationName(fn), Grouping: grouping}
	built := m.resultOwner(fn)
	data := []*ast.Node{}
	wiring := len(fn.Parameters()) > 0
	for _, parameter := range fn.Parameters() {
		kind := m.parameterKind(parameter)
		if kind >= dataParameter {
			data = append(data, parameter)
		}
		wiring = wiring && kind == behaviourParameter && m.collaboratorParameter(parameter)
	}
	if wiring && built == nil || m.composes(fn) {
		return Homeless{}, false
	}
	r := m.typeReads(fn)
	if built != nil && m.ownShape(built, fn) {
		built = nil
	}
	r.Reads = m.withoutShapes(r.Reads, fn)
	r.Commands = m.withoutShapes(r.Commands, fn)
	r.Calls = m.withoutShapes(r.Calls, fn)
	unpacked := m.unpacked(fn)
	if unpacked != nil && m.ownShape(unpacked, fn) {
		unpacked = nil
	}
	switch {
	case unpacked != nil:
		found.Home = Home{Kind: MoveHome, Type: unpacked, Unpacked: true}
	case len(data) == 1 && m.valueParameter(data[0], fn) && built != nil && built != m.TypeOwner(m.ctx.TypeChecker.GetTypeAtLocation(data[0].Name())):
		found.Home = Home{Kind: FactoryHome, Type: built}
	case len(r.Reads.order) > 0:
		found.Home = Home{Kind: MoveHome, Type: r.Reads.top()}
	case len(r.Commands.order) > 0:
		found.Home = Home{Kind: CommandHome, Type: r.Commands.top()}
	case len(r.Calls.order) > 0:
		found.Home = Home{Kind: CollaboratorHome, Type: r.Calls.top()}
	case built != nil:
		found.Home = Home{Kind: FactoryHome, Type: built}
	default:
		return Homeless{}, false
	}
	return found, true
}

// declarationHolder returns the declaration a function is written as: the function, or the variable, property or
// object member it initializes, whose type annotation belongs to it too.
func declarationHolder(fn *ast.Node) *ast.Node {
	if fn.Kind == ast.KindArrowFunction || fn.Kind == ast.KindFunctionExpression {
		return fn.Parent
	}
	return fn
}

// withoutShapes returns counted owners other than those that are the input shape of fn (see ownShape).
func (m *Analyzer) withoutShapes(c counts, fn *ast.Node) counts {
	kept := counts{}
	for _, owner := range c.order {
		if !m.ownShape(owner, fn) {
			for range c.by[owner] {
				kept.add(owner)
			}
		}
	}
	return kept
}

type shapeKey struct {
	owner *ast.Symbol
	fn    *ast.Node
}

// typeNames indexes, by name, the identifiers of a program's project files named like a class, interface, type alias
// or enum the project declares, wherever they are written: in types, expressions, imports and exports. It is built
// once per program from syntax alone and never mutated afterwards.
var typeNames = NewShared(func(program *compiler.Program) *callSites {
	_, declarations := Collect(program, func(n *ast.Node) bool {
		switch n.Kind {
		case ast.KindClassDeclaration, ast.KindInterfaceDeclaration, ast.KindTypeAliasDeclaration, ast.KindEnumDeclaration:
			return n.Name() != nil && n.Name().Kind == ast.KindIdentifier
		}
		return false
	})
	names := map[string]bool{}
	for _, found := range declarations {
		for _, declaration := range found {
			names[declaration.Name().Text()] = true
		}
	}
	_, nodes := Collect(program, func(n *ast.Node) bool { return n.Kind == ast.KindIdentifier && names[n.Text()] })
	index := &callSites{byName: map[string][]*ast.Node{}}
	for _, found := range nodes {
		for _, n := range found {
			index.byName[n.Text()] = append(index.byName[n.Text()], n)
		}
	}
	return index
})

// ownShape reports whether a project type is the input shape of fn: declared in fn's module only, the declared type of
// one of its parameters, and referenced in the program's project files nowhere but in fn's declaration (see
// declarationHolder) and its own declarations. Such a type, as a component's props, exists for that function and has no
// other reader to find knowledge on it, so it is no home for the function.
func (m *Analyzer) ownShape(owner *ast.Symbol, fn *ast.Node) bool {
	key := shapeKey{owner, fn}
	if result, ok := m.shapes[key]; ok {
		return result
	}
	if m.shapes == nil {
		m.shapes = map[shapeKey]bool{}
	}
	result := m.inputShape(owner, fn)
	m.shapes[key] = result
	return result
}

func (m *Analyzer) inputShape(owner *ast.Symbol, fn *ast.Node) bool {
	tc := m.ctx.TypeChecker
	file := ast.GetSourceFileOfNode(fn)
	if len(owner.Declarations) == 0 || slices.ContainsFunc(owner.Declarations, func(d *ast.Node) bool { return ast.GetSourceFileOfNode(d) != file }) {
		return false
	}
	if !slices.ContainsFunc(fn.Parameters(), func(parameter *ast.Node) bool {
		return parameter.Type() != nil && m.TypeOwner(tc.GetTypeAtLocation(parameter.Type())) == owner
	}) {
		return false
	}
	holder := declarationHolder(fn)
	within := func(outer *ast.Node, n *ast.Node) bool {
		return ast.GetSourceFileOfNode(outer) == ast.GetSourceFileOfNode(n) && encloses(outer, n)
	}
	for _, n := range typeNames.For(m.ctx.Program).byName[owner.Name] {
		if within(holder, n) || slices.ContainsFunc(owner.Declarations, func(d *ast.Node) bool { return within(d, n) }) {
			continue
		}
		symbol := tc.GetSymbolAtLocation(n)
		if symbol != nil && (symbol == owner || checker.SkipAlias(symbol, tc) == owner) {
			return false
		}
	}
	return true
}

// unpacked returns the project type whose fields the calls to fn unpack, the one they unpack most, or nil: a call
// unpacks a value when two or more of its primitive arguments read a property of one variable or of this, the one read
// most, the first in argument order on a tie.
func (m *Analyzer) unpacked(fn *ast.Node) *ast.Symbol {
	tc := m.ctx.TypeChecker
	found := counts{}
	for _, call := range m.callsOf(fn) {
		roots := map[any]int{}
		owners := map[any]*ast.Symbol{}
		var order []any
		for _, argument := range call.Arguments() {
			argument = Unwrap(argument)
			if argument.Kind != ast.KindPropertyAccessExpression || m.typeKind(tc.GetTypeAtLocation(argument)) != primitiveParameter {
				continue
			}
			root := Unwrap(argument.Expression())
			var key any
			switch root.Kind {
			case ast.KindThisKeyword:
				key = ast.GetThisContainer(root, false, false)
			case ast.KindIdentifier:
				if symbol := tc.GetSymbolAtLocation(root); symbol != nil {
					key = symbol
				}
			}
			if key == nil {
				continue
			}
			if owner := m.Owner(root); owner != nil {
				if roots[key] == 0 {
					order = append(order, key)
				}
				roots[key]++
				owners[key] = owner
			}
		}
		var best any
		for _, key := range order {
			if count := roots[key]; count >= 2 && (best == nil || count > roots[best]) {
				best = key
			}
		}
		if best != nil {
			found.add(owners[best])
		}
	}
	return found.top()
}

// callSites indexes, by name, the identifiers of a program's project files named like a function that may be homeless.
// It is built once per program from syntax alone and never mutated afterwards.
type callSites struct {
	byName map[string][]*ast.Node
}

var callSiteIndex = NewShared(func(program *compiler.Program) *callSites {
	_, functions := Collect(program, func(n *ast.Node) bool {
		if !ast.IsFunctionLike(n) || n.Body() == nil {
			return false
		}
		name := declarationName(n)
		return name != nil && name.Kind == ast.KindIdentifier
	})
	names := map[string]bool{}
	for _, found := range functions {
		for _, fn := range found {
			names[declarationName(fn).Text()] = true
		}
	}
	_, nodes := Collect(program, func(n *ast.Node) bool {
		return n.Kind == ast.KindIdentifier && names[n.Text()] && n.Parent.Kind != ast.KindImportSpecifier && n.Parent.Kind != ast.KindExportSpecifier
	})
	index := &callSites{byName: map[string][]*ast.Node{}}
	for _, found := range nodes {
		for _, n := range found {
			index.byName[n.Text()] = append(index.byName[n.Text()], n)
		}
	}
	return index
})

// calledBy returns the call whose callee is the identifier n, directly or as the name of a property access, or nil.
func calledBy(n *ast.Node) *ast.Node {
	callee := n
	if p := n.Parent; p.Kind == ast.KindPropertyAccessExpression && p.Name() == n {
		callee = p
	}
	if call := callee.Parent; call != nil && call.Kind == ast.KindCallExpression && call.Expression() == callee {
		return call
	}
	return nil
}

// callsOf returns the calls to fn in the program's project files, through import aliases. A private method's are
// searched in its class.
func (m *Analyzer) callsOf(fn *ast.Node) []*ast.Node {
	tc := m.ctx.TypeChecker
	symbol := functionSymbol(fn)
	name := declarationName(fn)
	if symbol == nil || name == nil {
		return nil
	}
	calls := []*ast.Node{}
	add := func(n *ast.Node) {
		if n == name {
			return
		}
		if call := calledBy(n); call != nil {
			if found := tc.GetSymbolAtLocation(n); found != nil && checker.SkipAlias(found, tc) == symbol {
				calls = append(calls, call)
			}
		}
	}
	if fn.Kind == ast.KindMethodDeclaration && ast.IsClassLike(fn.Parent) && privateMember(fn) {
		var walk func(*ast.Node) bool
		walk = func(n *ast.Node) bool {
			if (n.Kind == ast.KindIdentifier || n.Kind == ast.KindPrivateIdentifier) && n.Text() == name.Text() {
				add(n)
			}
			n.ForEachChild(walk)
			return false
		}
		fn.Parent.ForEachChild(walk)
		return calls
	}
	if name.Kind != ast.KindIdentifier {
		return nil
	}
	for _, n := range callSiteIndex.For(m.ctx.Program).byName[name.Text()] {
		add(n)
	}
	return calls
}

// injected reports whether a class field is given to the instance when it is built: a constructor parameter property,
// or a property without an initializer that its class's constructor assigns from one of its parameters.
func (m *Analyzer) injected(field *ast.Node) bool {
	if field.Kind == ast.KindParameter {
		return ast.IsParameterPropertyDeclaration(field, field.Parent)
	}
	if field.Kind != ast.KindPropertyDeclaration || field.Initializer() != nil || ast.HasSyntacticModifier(field, ast.ModifierFlagsStatic) {
		return false
	}
	tc := m.ctx.TypeChecker
	symbol := field.Symbol()
	for _, member := range field.Parent.Members() {
		if member.Kind != ast.KindConstructor || member.Body() == nil {
			continue
		}
		for _, statement := range member.Body().Statements() {
			if statement.Kind != ast.KindExpressionStatement {
				continue
			}
			assignment := Unwrap(statement.Expression())
			if assignment.Kind != ast.KindBinaryExpression || assignment.AsBinaryExpression().OperatorToken.Kind != ast.KindEqualsToken {
				continue
			}
			target, value := Unwrap(assignment.AsBinaryExpression().Left), Unwrap(assignment.AsBinaryExpression().Right)
			if target.Kind != ast.KindPropertyAccessExpression || Unwrap(target.Expression()).Kind != ast.KindThisKeyword || tc.GetSymbolAtLocation(target.Name()) != symbol || value.Kind != ast.KindIdentifier {
				continue
			}
			if source := tc.GetSymbolAtLocation(value); source != nil && source.ValueDeclaration != nil && source.ValueDeclaration.Kind == ast.KindParameter && source.ValueDeclaration.Parent == member {
				return true
			}
		}
	}
	return false
}

// classMember returns the member of a class that n is written in, or nil.
func classMember(n *ast.Node) *ast.Node {
	for ; n != nil && n.Parent != nil; n = n.Parent {
		if ast.IsClassLike(n.Parent) {
			return n
		}
	}
	return nil
}

// PrivateStepOf reads a private method as a private step, unless it is homeless (see HomelessOf). Its calls are every
// reference to it in its class, each a call from another member. When the only instance state it uses is one injected
// field of a project type, every use calling a member of it, it belongs in that field's type, or in the project type
// of a parameter whose members it reads; otherwise, called once, it belongs inlined into the member calling it. A
// method referenced other than by a call, calling itself, or used nowhere is not a step.
func (m *Analyzer) PrivateStepOf(fn *ast.Node) (PrivateStep, bool) {
	if fn.Kind != ast.KindMethodDeclaration || fn.Body() == nil || !ast.IsClassLike(fn.Parent) || !privateMember(fn) {
		return PrivateStep{}, false
	}
	if _, ok := m.HomelessOf(fn); ok {
		return PrivateStep{}, false
	}
	tc := m.ctx.TypeChecker
	symbol := fn.Symbol()
	name := fn.Name().Text()
	calls := []*ast.Node{}
	complete := true
	var references func(*ast.Node) bool
	references = func(n *ast.Node) bool {
		if (n.Kind == ast.KindIdentifier || n.Kind == ast.KindPrivateIdentifier) && n.Text() == name && n != fn.Name() && tc.GetSymbolAtLocation(n) == symbol {
			if call := calledBy(n); call != nil && !encloses(fn, call) {
				calls = append(calls, call)
			} else {
				complete = false
			}
		}
		return !complete || n.ForEachChild(references)
	}
	fn.Parent.ForEachChild(references)
	if !complete || len(calls) == 0 {
		return PrivateStep{}, false
	}
	step := PrivateStep{Method: fn, Calls: calls}
	if field := m.onlyField(fn); field != nil && !m.translates(fn, field) {
		if owner := m.TypeOwner(tc.GetTypeAtLocation(field.Name())); owner != nil {
			step.Field = field
			step.Home = Home{Kind: CollaboratorHome, Type: owner}
			if r := m.typeReads(fn); len(r.ParameterReads.order) > 0 && !m.forwards(fn, field) {
				step.Home = Home{Kind: MoveHome, Type: r.ParameterReads.top()}
			}
			return step, true
		}
	}
	if len(calls) != 1 {
		return PrivateStep{}, false
	}
	step.Home = Home{Kind: InlineHome, Caller: classMember(calls[0])}
	return step, true
}

// callOn reports whether call calls a method of the instance's field, as this.bus.execute(command).
func (m *Analyzer) callOn(call *ast.Node, field *ast.Node) bool {
	callee := Unwrap(call.Expression())
	if callee.Kind != ast.KindPropertyAccessExpression {
		return false
	}
	access := Unwrap(callee.Expression())
	if access.Kind != ast.KindPropertyAccessExpression || Unwrap(access.Expression()).Kind != ast.KindThisKeyword {
		return false
	}
	symbol := m.ctx.TypeChecker.GetSymbolAtLocation(access.Name())
	return symbol != nil && symbol.ValueDeclaration == field
}

// translates reports whether fn hands its injected field a value of one project type built from what it reads of
// another: an argument of a call on the field, directly or through a constant of fn initialized with it, that is a new
// expression, or a call not made on this, whose value, awaited, has a project owner that is neither a collaborator nor
// the owner of one of fn's parameters or of a member of their unions, with an argument reading a parameter of a project
// type, as this.bus.execute(new ZipCommand({ id: event.id })). Such a method connects two owners, and the class
// doing the translation is its home: neither the type it reads, which would then depend on the other, nor the
// collaborator it hands the result to.
func (m *Analyzer) translates(fn *ast.Node, field *ast.Node) bool {
	outside := m.classWork(fn)
	tc := m.ctx.TypeChecker
	given := map[*ast.Symbol]bool{}
	sources := map[*ast.Node]bool{}
	for _, parameter := range fn.Parameters() {
		t := tc.GetNonNullableType(tc.GetTypeAtLocation(parameter.Name()))
		members := []*checker.Type{t}
		if t.Flags()&checker.TypeFlagsUnion != 0 {
			members = append(members, t.Types()...)
		}
		for _, member := range members {
			if owner := m.TypeOwner(member); owner != nil {
				given[owner] = true
				sources[parameter] = true
			}
		}
	}
	reads := func(argument *ast.Node) bool {
		found := false
		var walk func(*ast.Node) bool
		walk = func(n *ast.Node) bool {
			if outside(n) {
				return false
			}
			if (n.Kind == ast.KindIdentifier || n.Kind == ast.KindPropertyAccessExpression) && sources[m.readParameter(n, fn)] {
				found = true
			}
			return found || n.ForEachChild(walk)
		}
		walk(argument)
		return found
	}
	built := func(n *ast.Node) bool {
		for n = Unwrap(n); n.Kind == ast.KindAwaitExpression; n = Unwrap(n.Expression()) {
		}
		if n.Kind == ast.KindIdentifier {
			symbol := tc.GetSymbolAtLocation(n)
			if symbol == nil || symbol.ValueDeclaration == nil || symbol.ValueDeclaration.Kind != ast.KindVariableDeclaration || !encloses(fn, symbol.ValueDeclaration) || !ast.IsVarConst(symbol.ValueDeclaration) || symbol.ValueDeclaration.Initializer() == nil {
				return false
			}
			for n = Unwrap(symbol.ValueDeclaration.Initializer()); n.Kind == ast.KindAwaitExpression; n = Unwrap(n.Expression()) {
			}
		}
		switch n.Kind {
		case ast.KindNewExpression:
		case ast.KindCallExpression:
			callee := Unwrap(n.Expression())
			for callee.Kind == ast.KindPropertyAccessExpression {
				callee = Unwrap(callee.Expression())
			}
			if callee.Kind == ast.KindThisKeyword || callee.Kind == ast.KindSuperKeyword {
				return false
			}
		default:
			return false
		}
		t := tc.GetTypeAtLocation(n)
		if awaited := checker.Checker_getAwaitedType(tc, t); awaited != nil {
			t = awaited
		}
		owner := m.TypeOwner(t)
		return owner != nil && !given[owner] && !m.Collaborator(owner) && slices.ContainsFunc(n.Arguments(), reads)
	}
	found := false
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if outside(n) {
			return false
		}
		if n.Kind == ast.KindCallExpression && m.callOn(n, field) && slices.ContainsFunc(n.Arguments(), built) {
			found = true
		}
		return found || n.ForEachChild(walk)
	}
	fn.Body().ForEachChild(walk)
	return found
}

// forwards reports whether everything fn reads from its parameters only reaches its injected field's calls: each read
// of a parameter's member (a property access on the parameter, or a name it destructures) is, as a whole, an argument of
// a call on field, or the bare test of a conditional or if choosing between such calls. A read fn computes with, as
// visit.leftAt ?? this.watch.now(), is not forwarded.
func (m *Analyzer) forwards(fn *ast.Node, field *ast.Node) bool {
	outside := m.classWork(fn)
	tc := m.ctx.TypeChecker
	parameter := func(symbol *ast.Symbol) bool {
		if symbol == nil || symbol.ValueDeclaration == nil {
			return false
		}
		declaration := symbol.ValueDeclaration
		for declaration.Kind == ast.KindBindingElement {
			declaration = declaration.Parent.Parent
		}
		return declaration.Kind == ast.KindParameter && declaration.Parent == fn
	}
	forwarded := func(read *ast.Node) bool {
		for read.Parent != nil && (Unwrap(read.Parent) != read.Parent || read.Parent.Kind == ast.KindAwaitExpression) {
			read = read.Parent
		}
		switch holder := read.Parent; holder.Kind {
		case ast.KindCallExpression:
			return holder.Expression() != read && m.callOn(holder, field)
		case ast.KindConditionalExpression:
			return holder.AsConditionalExpression().Condition == read
		case ast.KindIfStatement:
			return holder.Expression() == read
		}
		return false
	}
	reads := 0
	ok := true
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if outside(n) {
			return false
		}
		switch {
		case n.Kind == ast.KindPropertyAccessExpression && Unwrap(n.Expression()).Kind == ast.KindIdentifier && parameter(tc.GetSymbolAtLocation(Unwrap(n.Expression()))):
			read := n
			for read.Parent.Kind == ast.KindPropertyAccessExpression && read.Parent.Expression() == read {
				read = read.Parent
			}
			reads++
			ok = forwarded(read)
			return !ok
		case n.Kind == ast.KindIdentifier && n.Parent.Kind != ast.KindPropertyAccessExpression || n.Kind == ast.KindIdentifier && n.Parent.Expression() == n:
			if symbol := tc.GetSymbolAtLocation(n); symbol != nil && symbol.ValueDeclaration != nil && symbol.ValueDeclaration.Kind == ast.KindBindingElement && parameter(symbol) {
				reads++
				ok = forwarded(n)
				return !ok
			}
		}
		return n.ForEachChild(walk)
	}
	fn.Body().ForEachChild(walk)
	return ok && reads > 0
}

// onlyField returns the injected field that is the only instance state fn uses, when every use of it calls a member of
// it, or nil.
func (m *Analyzer) onlyField(fn *ast.Node) *ast.Node {
	outside := m.classWork(fn)
	tc := m.ctx.TypeChecker
	var field *ast.Node
	ok := true
	var walk func(*ast.Node) bool
	walk = func(n *ast.Node) bool {
		if outside(n) {
			return false
		}
		if (n.Kind == ast.KindThisKeyword || n.Kind == ast.KindSuperKeyword) && ast.GetThisContainer(n, false, false) == fn {
			access := n.Parent
			symbol := (*ast.Symbol)(nil)
			if n.Kind == ast.KindThisKeyword && access.Kind == ast.KindPropertyAccessExpression && access.Expression() == n {
				symbol = tc.GetSymbolAtLocation(access.Name())
			}
			if symbol == nil || symbol.ValueDeclaration == nil || field != nil && field != symbol.ValueDeclaration {
				ok = false
				return true
			}
			member := access.Parent
			if member.Kind != ast.KindPropertyAccessExpression || member.Expression() != access || member.Parent.Kind != ast.KindCallExpression || member.Parent.Expression() != member {
				ok = false
				return true
			}
			field = symbol.ValueDeclaration
		}
		return !ok || n.ForEachChild(walk)
	}
	fn.Body().ForEachChild(walk)
	if !ok || field == nil || !m.injected(field) {
		return nil
	}
	return field
}
