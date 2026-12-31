// Package playerjs solves the parameters that the YouTube web player computes in JavaScript.
package playerjs

import (
	"errors"
	"reflect"
	"regexp"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// statement is one top-level statement of the player and the names it uses.
type statement struct {
	source string
	uses   map[string]bool
}

var timestampPattern = regexp.MustCompile(`signatureTimestamp:(\d{5,})`)

// errNotFound reports a player without the expected function.
var errNotFound = errors.New("player has no address function")

// Extract returns a small script that defines `solver`, the function that rewrites a streaming address,
// and the signature timestamp of the player. Only the statements that the function needs are kept.
func Extract(player string) (script, timestamp string, err error) {
	program, err := parser.ParseFile(nil, "", player, parser.IgnoreRegExpErrors)
	if err != nil {
		return "", "", err
	}
	scope, body := playerBody(program)
	if body == nil {
		return "", "", errNotFound
	}
	var statements []statement
	owners := map[string][]int{}
	target, alias, aliasOwner := "", "", ""
	add := func(node ast.Node, source, name string) {
		owners[name] = append(owners[name], len(statements))
		statements = append(statements, statement{source: source, uses: references(node, scope)})
	}
	// Node positions leave parentheses out, so each source ends where the next node starts.
	text := func(node ast.Node, end file.Idx) string {
		return strings.TrimRight(player[node.Idx0()-1:end-1], " \t\r\n,;(")
	}
	for position, node := range body.List {
		end := body.RightBrace
		if position+1 < len(body.List) {
			end = body.List[position+1].Idx0()
		}
		switch node := node.(type) {
		case *ast.FunctionDeclaration:
			add(node, text(node, end), node.Function.Name.Name.String())
		case *ast.VariableStatement, *ast.LexicalDeclaration:
			list := bindings(node)
			for index, binding := range list {
				bindingEnd := end
				if index+1 < len(list) {
					bindingEnd = list[index+1].Idx0()
				}
				identifier, ok := binding.Target.(*ast.Identifier)
				if !ok || binding.Initializer == nil {
					continue
				}
				name := identifier.Name.String()
				add(binding.Initializer, text(binding, bindingEnd), name)
				if isSolver(binding.Initializer) {
					target = name
				}
			}
		case *ast.ExpressionStatement:
			assignment, ok := node.Expression.(*ast.AssignExpression)
			if !ok {
				continue
			}
			name := path(assignment.Left)
			if name == "" {
				continue
			}
			if isSolver(assignment.Right) {
				target = name
			}
			// The player assigns methods through a short alias: `g.k = g.Name.prototype; g.k.method = function...`.
			if owner, ok := strings.CutSuffix(path(assignment.Right), ".prototype"); ok {
				alias, aliasOwner = name+".", owner
				name = owner
			} else if alias != "" && strings.HasPrefix(name, alias) {
				name = aliasOwner
			}
			add(node, text(node, end), ownerName(name, scope))
		}
	}
	if target == "" {
		return "", "", errNotFound
	}
	selected := make([]bool, len(statements))
	pending := []string{target}
	visited := map[string]bool{}
	for len(pending) > 0 {
		name := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if visited[name] {
			continue
		}
		visited[name] = true
		for _, index := range owners[name] {
			selected[index] = true
			for used := range statements[index].uses {
				pending = append(pending, used)
			}
		}
	}
	var output strings.Builder
	output.WriteString("var solver=(function(" + scope + "){var window={},document={},self=window,navigator={},location={}")
	for name := range visited {
		if len(owners[name]) > 0 && !strings.Contains(name, ".") {
			output.WriteString("," + name)
		}
	}
	output.WriteString(";\n")
	for index, statement := range statements {
		switch {
		case !selected[index]:
		case strings.HasPrefix(statement.source, "function"):
			output.WriteString(statement.source + "\n")
		default:
			// An initializer that needs a browser fails alone.
			output.WriteString("try{" + statement.source + "}catch(e){}\n")
		}
	}
	output.WriteString("return " + target + "})({});\n")
	if match := timestampPattern.FindStringSubmatch(player); match != nil {
		timestamp = match[1]
	}
	return output.String(), timestamp, nil
}

// playerBody returns the parameter name and the body of the function that contains the player.
func playerBody(program *ast.Program) (parameter string, body *ast.BlockStatement) {
	for _, node := range program.Body {
		statement, ok := node.(*ast.ExpressionStatement)
		if !ok {
			continue
		}
		call, ok := statement.Expression.(*ast.CallExpression)
		if !ok {
			continue
		}
		function, ok := call.Callee.(*ast.FunctionLiteral)
		if !ok || len(function.ParameterList.List) == 0 {
			continue
		}
		if identifier, ok := function.ParameterList.List[0].Target.(*ast.Identifier); ok {
			return identifier.Name.String(), function.Body
		}
	}
	return "", nil
}

// bindings returns the variables declared by a statement.
func bindings(node ast.Statement) []*ast.Binding {
	switch node := node.(type) {
	case *ast.VariableStatement:
		return node.List
	case *ast.LexicalDeclaration:
		return node.List
	}
	return nil
}

// path returns a dotted name such as g.Name.prototype, or an empty string for other expressions.
func path(node ast.Expression) string {
	switch node := node.(type) {
	case *ast.Identifier:
		return node.Name.String()
	case *ast.DotExpression:
		if left := path(node.Left); left != "" {
			return left + "." + node.Identifier.Name.String()
		}
	}
	return ""
}

// ownerName returns the declared name that an assignment changes: `g.Name` or `name`.
func ownerName(name, scope string) string {
	parts := strings.Split(name, ".")
	if parts[0] == scope && len(parts) > 1 {
		return parts[0] + "." + parts[1]
	}
	return parts[0]
}

// isSolver recognizes the function that builds a streaming address: it has three parameters and sets `alr` to `yes`.
func isSolver(node ast.Expression) bool {
	function, ok := node.(*ast.FunctionLiteral)
	if !ok || len(function.ParameterList.List) < 3 {
		return false
	}
	for _, node := range function.Body.List {
		statement, ok := node.(*ast.ExpressionStatement)
		if !ok {
			continue
		}
		call, ok := statement.Expression.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) != 2 {
			continue
		}
		name, first := call.ArgumentList[0].(*ast.StringLiteral)
		value, second := call.ArgumentList[1].(*ast.StringLiteral)
		if first && second && name.Value == "alr" && value.Value == "yes" {
			return true
		}
	}
	return false
}

// references returns the free names of a node. Members of the player object are returned as `g.Name`.
func references(node any, scope string) map[string]bool {
	w := &walker{scope: scope, found: map[string]bool{}}
	w.walk(reflect.ValueOf(node))
	return w.found
}

// walker visits a syntax tree and tracks the declared names of each scope.
type walker struct {
	scope  string
	scopes []map[string]bool
	found  map[string]bool
}

// within visits values inside a new scope that declares the given names.
func (w *walker) within(names map[string]bool, values ...any) {
	w.scopes = append(w.scopes, names)
	for _, value := range values {
		w.walk(reflect.ValueOf(value))
	}
	w.scopes = w.scopes[:len(w.scopes)-1]
}

// use records a name that no scope declares.
func (w *walker) use(name string) {
	for _, names := range w.scopes {
		if names[name] {
			return
		}
	}
	w.found[name] = true
}

// walk visits a value. Node types that change scopes or contain property names have their own case.
func (w *walker) walk(value reflect.Value) {
	for value.Kind() == reflect.Interface {
		value = value.Elem()
	}
	if !value.IsValid() || value.Kind() == reflect.Pointer && value.IsNil() {
		return
	}
	if value.CanInterface() {
		switch node := value.Interface().(type) {
		case *ast.Identifier:
			w.use(node.Name.String())
			return
		case *ast.DotExpression:
			if name := path(node.Left); name == w.scope {
				w.use(name + "." + node.Identifier.Name.String())
				return
			}
			w.walk(reflect.ValueOf(node.Left))
			return
		case *ast.PropertyShort:
			w.use(node.Name.Name.String())
			w.walk(reflect.ValueOf(node.Initializer))
			return
		case *ast.FunctionLiteral:
			names := parameters(node.ParameterList, node.DeclarationList)
			names["arguments"] = true
			if node.Name != nil {
				names[node.Name.Name.String()] = true
			}
			w.within(names, node.ParameterList, node.Body)
			return
		case *ast.ArrowFunctionLiteral:
			w.within(parameters(node.ParameterList, node.DeclarationList), node.ParameterList, node.Body)
			return
		case *ast.ClassLiteral:
			names := map[string]bool{}
			if node.Name != nil {
				names[node.Name.Name.String()] = true
			}
			w.within(names, node.SuperClass, node.Body)
			return
		case *ast.BlockStatement:
			w.within(declared(node.List), node.List)
			return
		case *ast.SwitchStatement:
			names := map[string]bool{}
			for _, part := range node.Body {
				for name := range declared(part.Consequent) {
					names[name] = true
				}
			}
			w.within(names, node.Discriminant, node.Body)
			return
		case *ast.CatchStatement:
			names := map[string]bool{}
			targets(node.Parameter, names)
			w.within(names, node.Body)
			return
		case *ast.ForStatement, *ast.ForInStatement, *ast.ForOfStatement:
			names := map[string]bool{}
			loopNames(node, names)
			w.scopes = append(w.scopes, names)
			w.fields(value.Elem())
			w.scopes = w.scopes[:len(w.scopes)-1]
			return
		case *ast.LabelledStatement:
			w.walk(reflect.ValueOf(node.Statement))
			return
		case *ast.BranchStatement, *ast.MetaProperty, *ast.StringLiteral, *ast.NumberLiteral, *ast.RegExpLiteral, token.Token:
			return
		}
	}
	w.fields(value)
}

// fields visits every child of a structure, list or pointer.
func (w *walker) fields(value reflect.Value) {
	switch value.Kind() {
	case reflect.Pointer:
		w.walk(value.Elem())
	case reflect.Slice:
		for index := range value.Len() {
			w.walk(value.Index(index))
		}
	case reflect.Struct:
		for index := range value.NumField() {
			if field := value.Type().Field(index); field.IsExported() && field.Name != "DeclarationList" {
				w.walk(value.Field(index))
			}
		}
	}
}

// parameters returns the names declared by parameters and by the `var` statements of a function.
func parameters(list *ast.ParameterList, variables []*ast.VariableDeclaration) map[string]bool {
	names := map[string]bool{}
	if list != nil {
		for _, binding := range list.List {
			targets(binding.Target, names)
		}
		targets(list.Rest, names)
	}
	for _, variable := range variables {
		for _, binding := range variable.List {
			targets(binding.Target, names)
		}
	}
	return names
}

// declared returns the block-scoped names of a statement list.
func declared(list []ast.Statement) map[string]bool {
	names := map[string]bool{}
	for _, node := range list {
		switch node := node.(type) {
		case *ast.LexicalDeclaration:
			for _, binding := range node.List {
				targets(binding.Target, names)
			}
		case *ast.FunctionDeclaration:
			names[node.Function.Name.Name.String()] = true
		case *ast.ClassDeclaration:
			names[node.Class.Name.Name.String()] = true
		}
	}
	return names
}

// loopNames adds the names declared in the head of a loop.
func loopNames(node any, names map[string]bool) {
	var head any
	switch node := node.(type) {
	case *ast.ForStatement:
		head = node.Initializer
	case *ast.ForInStatement:
		head = node.Into
	case *ast.ForOfStatement:
		head = node.Into
	}
	switch head := head.(type) {
	case *ast.ForLoopInitializerLexicalDecl:
		for _, binding := range head.LexicalDeclaration.List {
			targets(binding.Target, names)
		}
	case *ast.ForDeclaration:
		targets(head.Target, names)
	}
}

// targets adds the names of a declaration, including destructuring.
func targets(node any, names map[string]bool) {
	switch node := node.(type) {
	case *ast.Identifier:
		names[node.Name.String()] = true
	case *ast.ArrayPattern:
		for _, element := range node.Elements {
			targets(element, names)
		}
		targets(node.Rest, names)
	case *ast.ObjectPattern:
		for _, property := range node.Properties {
			switch property := property.(type) {
			case *ast.PropertyShort:
				names[property.Name.Name.String()] = true
			case *ast.PropertyKeyed:
				targets(property.Value, names)
			}
		}
		targets(node.Rest, names)
	case *ast.AssignExpression:
		targets(node.Left, names)
	}
}
