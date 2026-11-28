// Package ojson edits a JSON settings file without reordering the keys the
// user already has, so our changes show up as a small, readable difference.
package ojson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Value is one JSON value. Exactly one of the fields is in use.
type Value struct {
	Members []Member // an object, when IsObject
	Items   []*Value // an array, when IsArray
	Scalar  any      // string, json.Number, bool or nil otherwise

	IsObject bool
	IsArray  bool
}

// Member is one key of an object.
type Member struct {
	Key string
	Val *Value
}

// Parse reads a JSON document. Empty input gives an empty object.
func Parse(data []byte) (*Value, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Object(), nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected text after the JSON document")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (*Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return &Value{Scalar: tok}, nil
	}
	switch delim {
	case '{':
		obj := Object()
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyTok.(string)
			val, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			obj.Members = append(obj.Members, Member{key, val})
		}
		_, err := dec.Token()
		return obj, err
	case '[':
		arr := Array()
		for dec.More() {
			val, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			arr.Items = append(arr.Items, val)
		}
		_, err := dec.Token()
		return arr, err
	}
	return nil, errors.New("unexpected JSON delimiter")
}

// Object makes an empty object.
func Object() *Value { return &Value{IsObject: true} }

// Array makes an empty array.
func Array() *Value { return &Value{IsArray: true} }

// String makes a string value.
func String(s string) *Value { return &Value{Scalar: s} }

// Number makes a whole-number value.
func Number(n int) *Value { return &Value{Scalar: json.Number(itoa(n))} }

func itoa(n int) string {
	data, _ := json.Marshal(n)
	return string(data)
}

// Get returns the value under key, or nil.
func (v *Value) Get(key string) *Value {
	if v == nil || !v.IsObject {
		return nil
	}
	for _, m := range v.Members {
		if m.Key == key {
			return m.Val
		}
	}
	return nil
}

// Set puts a value under key, keeping the key's place if it exists.
func (v *Value) Set(key string, val *Value) {
	for i, m := range v.Members {
		if m.Key == key {
			v.Members[i].Val = val
			return
		}
	}
	v.Members = append(v.Members, Member{key, val})
}

// Delete removes a key.
func (v *Value) Delete(key string) {
	for i, m := range v.Members {
		if m.Key == key {
			v.Members = append(v.Members[:i], v.Members[i+1:]...)
			return
		}
	}
}

// Ensure returns the object or array under key, creating it if missing.
func (v *Value) Ensure(key string, array bool) *Value {
	if cur := v.Get(key); cur != nil && cur.IsArray == array && cur.IsObject == !array {
		return cur
	}
	fresh := Object()
	if array {
		fresh = Array()
	}
	v.Set(key, fresh)
	return fresh
}

// Str returns the string held, or "".
func (v *Value) Str() string {
	if v == nil {
		return ""
	}
	s, _ := v.Scalar.(string)
	return s
}

// Marshal writes the document with two-space indentation.
func Marshal(v *Value) []byte {
	var b bytes.Buffer
	write(&b, v, 0)
	b.WriteByte('\n')
	return b.Bytes()
}

func write(b *bytes.Buffer, v *Value, depth int) {
	pad := strings.Repeat("  ", depth+1)
	end := strings.Repeat("  ", depth)
	switch {
	case v == nil:
		b.WriteString("null")
	case v.IsObject:
		if len(v.Members) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, m := range v.Members {
			b.WriteString(pad)
			b.Write(scalar(m.Key))
			b.WriteString(": ")
			write(b, m.Val, depth+1)
			if i < len(v.Members)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(end + "}")
	case v.IsArray:
		if len(v.Items) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, item := range v.Items {
			b.WriteString(pad)
			write(b, item, depth+1)
			if i < len(v.Items)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(end + "]")
	default:
		b.Write(scalar(v.Scalar))
	}
}

func scalar(x any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(x)
	return bytes.TrimRight(b.Bytes(), "\n")
}
