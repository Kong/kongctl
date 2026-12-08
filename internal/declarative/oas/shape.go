package oas

import (
	"reflect"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

var (
	documentType = reflect.TypeFor[openapi3.T]()
	schemaType   = reflect.TypeFor[openapi3.Schema]()
	pathItemType = reflect.TypeFor[openapi3.PathItem]()
)

// The library's model supplies structural context without decoding and re-encoding
// user values through typed structs or eagerly resolving unrelated content. A
// nil shape means literal data: examples, defaults, extensions, and unknown fields.
func objectType(shape reflect.Type) reflect.Type {
	if shape == nil {
		return nil
	}
	for shape.Kind() == reflect.Pointer {
		shape = shape.Elem()
	}
	if shape.Kind() == reflect.Struct {
		if value, ok := shape.FieldByName("Value"); ok && strings.HasSuffix(shape.Name(), "Ref") {
			return objectType(value.Type)
		}
		switch shape {
		case reflect.TypeFor[openapi3.AdditionalProperties](), reflect.TypeFor[openapi3.BoolSchema]():
			return schemaType
		}
	}
	return shape
}

func isReference(shape reflect.Type) bool {
	if shape == nil {
		return false
	}
	for shape.Kind() == reflect.Pointer {
		shape = shape.Elem()
	}
	if shape == pathItemType || objectType(shape) == schemaType {
		return true
	}
	if shape.Kind() != reflect.Struct {
		return false
	}
	_, hasRef := shape.FieldByName("Ref")
	_, hasValue := shape.FieldByName("Value")
	return hasRef && hasValue
}

func childType(shape reflect.Type, key string) reflect.Type {
	shape = objectType(shape)
	if shape == nil {
		return nil
	}
	switch shape {
	case reflect.TypeFor[openapi3.Paths](), reflect.TypeFor[openapi3.Callback]():
		if strings.HasPrefix(key, "x-") {
			return nil
		}
		return reflect.TypeFor[openapi3.PathItem]()
	case reflect.TypeFor[openapi3.Responses]():
		if strings.HasPrefix(key, "x-") {
			return nil
		}
		return reflect.TypeFor[openapi3.ResponseRef]()
	}
	if shape.Kind() == reflect.Map || shape.Kind() == reflect.Slice {
		return shape.Elem()
	}
	if shape.Kind() != reflect.Struct {
		return nil
	}
	for field := range shape.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if field.Anonymous && name == "" {
			if child := childType(field.Type, key); child != nil {
				return child
			}
		}
		if name == key && name != "" && name != "-" {
			return field.Type
		}
	}
	return nil
}

func referenceHasMetadata(shape reflect.Type, key string) bool {
	shape = objectType(shape)
	if shape == nil || shape.Kind() != reflect.Struct {
		return false
	}
	field, ok := shape.FieldByNameFunc(func(name string) bool { return strings.EqualFold(name, key) })
	if !ok {
		return false
	}
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	return name == key
}
