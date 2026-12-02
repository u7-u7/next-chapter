package careercompose

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
)

// encoding/json tolerates duplicate keys and lone surrogate escapes. Reject
// both before typed decoding so malformed output cannot be silently repaired.
func uniqueJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	v, e := readValue(d, 0)
	if e != nil {
		return e
	}
	if _, e = d.Token(); e != io.EOF {
		return ErrInvalid
	}
	object, ok := v.(map[string]any)
	if !ok {
		return ErrInvalid
	}
	for k := range object {
		if k != "group_order" && k != "requirement_links" {
			return ErrInvalid
		}
	}
	if links, exists := object["requirement_links"]; exists {
		arr, ok := links.([]any)
		if !ok {
			return ErrInvalid
		}
		for _, l := range arr {
			o, ok := l.(map[string]any)
			if !ok {
				return ErrInvalid
			}
			if len(o) != 2 {
				return ErrInvalid
			}
			for k := range o {
				if k != "group_id" && k != "requirement_ids" {
					return ErrInvalid
				}
			}
		}
	}
	return nil
}
func readValue(d *json.Decoder, depth int) (any, error) {
	if depth > 8 {
		return nil, ErrInvalid
	}
	token, e := d.Token()
	if e != nil {
		return nil, e
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		m := map[string]any{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return nil, e
			}
			s, ok := key.(string)
			if !ok {
				return nil, ErrInvalid
			}
			if _, ok = m[s]; ok {
				return nil, ErrInvalid
			}
			v, e := readValue(d, depth+1)
			if e != nil {
				return nil, e
			}
			m[s] = v
		}
		end, e := d.Token()
		if e != nil || end != json.Delim('}') {
			return nil, ErrInvalid
		}
		return m, nil
	case '[':
		a := []any{}
		for d.More() {
			v, e := readValue(d, depth+1)
			if e != nil {
				return nil, e
			}
			a = append(a, v)
		}
		end, e := d.Token()
		if e != nil || end != json.Delim(']') {
			return nil, ErrInvalid
		}
		return a, nil
	}
	return nil, ErrInvalid
}
func validUnicodeEscapes(raw []byte) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		if i+1 >= len(raw) {
			return false
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return false
		}
		n, e := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if n >= 0xDC00 && n <= 0xDFFF {
			return false
		}
		if n >= 0xD800 && n <= 0xDBFF {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, e := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if e != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}
