package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
)

const (
	destinationName      = "dst"
	destinationPrefix    = destinationName + "."
	initName             = "init"
	setterOption         = "setter"
	assignmentSeparator  = "="
	customSetterFormat   = "%s(&%s)"
	invalidSetterMessage = "setter must name one function declared in the current package"
	stringType           = "string"
	intType              = "int"
	boolType             = "bool"
	optionalBoolType     = "*bool"
	stringsType          = "[]string"
	intsType             = "[]int"
	anyType              = "any"
	emptyInterfaceType   = "interface{}"
	stringSetter         = "kitconfig.String(&%s)"
	intSetter            = "kitconfig.Int(&%s)"
	boolSetter           = "kitconfig.Bool(&%s)"
	optionalBoolSetter   = "kitconfig.BoolPtr(&%s)"
	stringsSetter        = "kitconfig.Strings(&%s)"
	intsSetter           = "kitconfig.Ints(&%s)"
	valueSetter          = "func(value any, at string) error { return kitconfig.DecodeObject(value, at, %s(&%s)) }"
	objectSetter         = "kitconfig.Object(&%s, %s)"
	listSetter           = "kitconfig.ObjectList(&%s, %s)"
	objectMapSetter      = "kitconfig.ObjectMap(&%s, %s)"
	rawMapSetter         = "kitconfig.RawMap(&%s)"
	stringMapSetter      = "kitconfig.StringMap(&%s)"
	intMapSetter         = "kitconfig.MapOf(&%s, kitconfig.WeakInt)"
	boolMapSetter        = "kitconfig.MapOf(&%s, kitconfig.WeakBool)"
	mapItem              = "item"
	mapSetter            = `kitconfig.MapOf(&%s, func(value any, at string) (%s, error) {
		var item %s
		err := %s(value, at)
		return item, err
	})`
	unsupportedTypeFormat = "unsupported field type %s"
	mapKeyErrorFormat     = "map key must be string, got %s"
)

func (g *generator) fieldSetter(expr ast.Expr, dst, options string) (string, error) {
	var setter string
	for option := range strings.SplitSeq(options, optionSeparator) {
		key, name, _ := strings.Cut(option, assignmentSeparator)
		if key != setterOption {
			continue
		}
		if setter != emptyName || g.names[name] != token.FUNC || name == blankName || name == initName || name == destinationName {
			return emptyName, errors.New(invalidSetterMessage)
		}
		setter = name
	}
	if setter != emptyName {
		return fmt.Sprintf(customSetterFormat, setter, dst), nil
	}
	return g.setter(expr, dst)
}

func (g *generator) setter(expr ast.Expr, dst string) (string, error) {
	expr = ast.Unparen(expr)
	name := types.ExprString(expr)
	switch name {
	case stringType:
		return fmt.Sprintf(stringSetter, dst), nil
	case intType:
		return fmt.Sprintf(intSetter, dst), nil
	case boolType:
		return fmt.Sprintf(boolSetter, dst), nil
	case optionalBoolType:
		return fmt.Sprintf(optionalBoolSetter, dst), nil
	case stringsType:
		return fmt.Sprintf(stringsSetter, dst), nil
	case intsType:
		return fmt.Sprintf(intsSetter, dst), nil
	}
	switch field := expr.(type) {
	case *ast.MapType:
		return g.mapSetter(field, dst)
	case *ast.Ident:
		if g.structs[name] != nil {
			return fmt.Sprintf(valueSetter, g.table(name), dst), nil
		}
	case *ast.StarExpr:
		child := types.ExprString(field.X)
		if g.structs[child] != nil {
			return fmt.Sprintf(objectSetter, dst, g.table(child)), nil
		}
	case *ast.ArrayType:
		child := types.ExprString(field.Elt)
		if field.Len == nil && g.structs[child] != nil {
			return fmt.Sprintf(listSetter, dst, g.table(child)), nil
		}
	}
	return emptyName, fmt.Errorf(unsupportedTypeFormat, name)
}

func (g *generator) mapSetter(field *ast.MapType, dst string) (string, error) {
	if key := types.ExprString(field.Key); key != stringType {
		return emptyName, fmt.Errorf(mapKeyErrorFormat, key)
	}
	name := types.ExprString(field.Value)
	switch name {
	case stringType:
		return fmt.Sprintf(stringMapSetter, dst), nil
	case anyType, emptyInterfaceType:
		return fmt.Sprintf(rawMapSetter, dst), nil
	case intType:
		return fmt.Sprintf(intMapSetter, dst), nil
	case boolType:
		return fmt.Sprintf(boolMapSetter, dst), nil
	}
	if g.structs[name] != nil {
		return fmt.Sprintf(objectMapSetter, dst, g.table(name)), nil
	}
	setter, err := g.setter(field.Value, mapItem)
	if err != nil {
		return emptyName, err
	}
	return fmt.Sprintf(mapSetter, dst, name, name, setter), nil
}
