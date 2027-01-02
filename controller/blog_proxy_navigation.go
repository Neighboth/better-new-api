package controller

import (
	"bytes"
	"io"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"golang.org/x/net/html"
)

// rewriteBlogScriptNavigation changes only parsed location assignments/calls;
// comments, strings and unrelated object properties retain their exact bytes.
// Opaque sandbox origins cannot intercept native Location via Navigation API.
func rewriteBlogScriptNavigation(source string, handler bool) string {
	prefix := ""
	parsedSource := source
	if handler {
		prefix = "function __blogHandler(event){\n"
		parsedSource = prefix + source + "\n}"
	}
	program, err := parser.ParseFile(nil, "", parsedSource, 0)
	if err != nil {
		return source
	}
	type replacement struct {
		start, end int
		value      string
	}
	var replacements []replacement
	blocked := make(map[string]bool)
	// Be conservative around local bindings named location/window/self. An
	// application-defined object must never acquire browser navigation semantics.
	walkBlogScriptAST(reflect.ValueOf(program), func(node any) {
		if binding, ok := node.(*ast.Binding); ok {
			walkBlogScriptAST(reflect.ValueOf(binding.Target), func(target any) {
				if id, ok := target.(*ast.Identifier); ok {
					blocked[id.Name.String()] = true
				}
			})
		}
		if function, ok := node.(*ast.FunctionLiteral); ok && function.Name != nil {
			blocked[function.Name.Name.String()] = true
		}
	})
	walkBlogScriptAST(reflect.ValueOf(program), func(node any) {
		var expression ast.Expression
		assignment := false
		switch node := node.(type) {
		case *ast.AssignExpression:
			expression, assignment = node.Left, true
		case *ast.CallExpression:
			expression = node.Callee
		default:
			return
		}
		path := blogLocationPath(expression)
		if len(path) == 0 || blocked[path[0]] {
			return
		}
		if path[0] == "window" || path[0] == "self" || path[0] == "globalThis" {
			path = path[1:]
		}
		if len(path) == 0 || path[0] != "location" || len(path) > 2 {
			return
		}
		replace := "window.__blogProxyLocation"
		if len(path) == 1 {
			if !assignment {
				return
			}
			replace += ".href"
		} else {
			property := path[1]
			if assignment {
				if !strings.Contains("|href|hash|pathname|search|protocol|host|hostname|port|", "|"+property+"|") {
					return
				}
			} else if property != "assign" && property != "replace" && property != "reload" {
				return
			}
			replace += "." + property
		}
		start, end := int(expression.Idx0())-1-len(prefix), int(expression.Idx1())-1-len(prefix)
		if start >= 0 && end <= len(source) && start < end {
			replacements = append(replacements, replacement{start, end, replace})
		}
	})
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start > replacements[j].start })
	last := len(source)
	for _, change := range replacements {
		if change.end > last {
			continue
		}
		source = source[:change.start] + change.value + source[change.end:]
		last = change.start
	}
	return source
}

// goja exposes no AST visitor. Walk only exported AST fields and slices, never
// source-file metadata; declaration lists can point at already visited nodes.
func walkBlogScriptAST(value reflect.Value, visit func(any)) {
	seen := make(map[uintptr]bool)
	var walk func(reflect.Value, int)
	walk = func(value reflect.Value, depth int) {
		if !value.IsValid() || depth > 512 {
			return
		}
		if value.Kind() == reflect.Interface {
			if !value.IsNil() {
				walk(value.Elem(), depth+1)
			}
			return
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() || seen[value.Pointer()] {
				return
			}
			seen[value.Pointer()] = true
			if value.CanInterface() {
				visit(value.Interface())
			}
			walk(value.Elem(), depth+1)
			return
		}
		switch value.Kind() {
		case reflect.Struct:
			if value.Type().PkgPath() != "github.com/dop251/goja/ast" {
				return
			}
			for i := 0; i < value.NumField(); i++ {
				if value.Type().Field(i).IsExported() {
					walk(value.Field(i), depth+1)
				}
			}
		case reflect.Slice:
			for i := 0; i < value.Len(); i++ {
				walk(value.Index(i), depth+1)
			}
		}
	}
	walk(value, 0)
}

func blogLocationPath(expression ast.Expression) []string {
	switch expression := expression.(type) {
	case *ast.Identifier:
		return []string{expression.Name.String()}
	case *ast.DotExpression:
		if path := blogLocationPath(expression.Left); path != nil {
			return append(path, expression.Identifier.Name.String())
		}
	case *ast.BracketExpression:
		if key, ok := expression.Member.(*ast.StringLiteral); ok {
			if path := blogLocationPath(expression.Left); path != nil {
				return append(path, key.Value.String())
			}
		}
	}
	return nil
}

// Rewrite executable HTML attributes and scripts before injecting our own
// bootstrap. External scripts use the same scoped reader grant.
func rewriteBlogDocumentNavigation(payload []byte, target, proxy string) []byte {
	base, err := url.Parse(target)
	if err != nil {
		return payload
	}
	var output bytes.Buffer
	tokens := html.NewTokenizer(bytes.NewReader(payload))
	javascript := false
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF {
				return payload
			}
			return output.Bytes()
		}
		raw := tokens.Raw()
		if kind == html.TextToken && javascript {
			output.WriteString(rewriteBlogScriptNavigation(string(raw), false))
			continue
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			if kind == html.EndTagToken {
				javascript = false
			}
			output.Write(raw)
			continue
		}
		token := tokens.Token()
		changed := false
		javascript = token.Data == "script"
		for i := range token.Attr {
			attribute := &token.Attr[i]
			if token.Data == "script" && attribute.Key == "type" && attribute.Val != "" && attribute.Val != "text/javascript" && attribute.Val != "application/javascript" && attribute.Val != "module" {
				javascript = false
			}
			if strings.HasPrefix(attribute.Key, "on") {
				rewritten := rewriteBlogScriptNavigation(attribute.Val, true)
				changed = changed || rewritten != attribute.Val
				attribute.Val = rewritten
			}
		}
		if javascript {
			proxied := false
			for i := range token.Attr {
				attribute := &token.Attr[i]
				if attribute.Key != "src" {
					continue
				}
				reference, err := url.Parse(attribute.Val)
				if err != nil {
					continue
				}
				resolved := base.ResolveReference(reference)
				if resolved.Scheme == base.Scheme && resolved.Host == base.Host && resolved.User == nil {
					attribute.Val = proxy + url.QueryEscape(resolved.String()) + "&script=1"
					changed = true
					proxied = true
				}
			}
			if proxied {
				attributes := token.Attr[:0]
				for _, attribute := range token.Attr {
					if attribute.Key != "integrity" && attribute.Key != "crossorigin" {
						attributes = append(attributes, attribute)
					}
				}
				token.Attr = append(attributes, html.Attribute{Key: "crossorigin", Val: "anonymous"})
			}
		}
		if changed {
			output.WriteString(token.String())
		} else {
			output.Write(raw)
		}
	}
}
