package config

import (
	"encoding"
	"reflect"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// typeMismatch matches the message of go-toml for a value of the wrong type:
// the TOML type, and the struct and the field that the value was decoded
// into.
var typeMismatch = regexp.MustCompile(`cannot decode TOML (.+) into struct field config\.(\w+)\.(\w+) of type`)

// decodeMessage returns the message of a decoding error. For a value of the
// wrong type, it names the key and the expected type as the documentation
// does, because go-toml names the Go types of the loader. Any other message
// is that of go-toml.
func decodeMessage(de *toml.DecodeError) string {
	m := typeMismatch.FindStringSubmatch(de.Error())
	if m == nil {
		return de.Error()
	}
	field, ok := findField(reflect.TypeFor[file](), m[2], m[3])
	if !ok {
		return de.Error()
	}
	key := de.Key()
	// Within an inline table, go-toml reports the key of the table.
	if name := field.Tag.Get("toml"); len(key) == 0 || key[len(key)-1] != name {
		key = append(key[:len(key):len(key)], name)
	}
	return keyName(key) + " must be " + tomlType(field.Type) + ", not " + withArticle(m[1])
}

// findField returns the field of the struct named structName within t.
func findField(t reflect.Type, structName, name string) (reflect.StructField, bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return reflect.StructField{}, false
	}
	if t.Name() == structName {
		return t.FieldByName(name)
	}
	for i := range t.NumField() {
		if f, ok := findField(t.Field(i).Type, structName, name); ok {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// keyName writes a key like the documentation, such as [git].executable or
// [[launchers]].command.
func keyName(key toml.Key) string {
	last := len(key) - 1
	if last == 0 {
		return key[0]
	}
	table := "[" + strings.Join(key[:last], ".") + "]"
	root := reflect.TypeFor[file]()
	for i := range root.NumField() {
		if f := root.Field(i); f.Tag.Get("toml") == key[0] && f.Type.Kind() == reflect.Slice {
			table = "[" + table + "]"
		}
	}
	return table + "." + key[last]
}

// tomlType describes the TOML type that a field of type t reads.
func tomlType(t reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return "a string"
	}
	switch t.Kind() {
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Struct {
			return "an array of tables"
		}
		return "an array of strings"
	case reflect.Struct:
		return "a table"
	case reflect.Int:
		return "an integer"
	case reflect.Bool:
		return "a boolean"
	default:
		return "a string"
	}
}

// withArticle returns the name of a TOML type with its article.
func withArticle(name string) string {
	if strings.ContainsRune("aeiou", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}
