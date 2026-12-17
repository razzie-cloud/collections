package model

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ExactDecimal expands a JSON number without a floating-point conversion.
func ExactDecimal(n json.Number) (string, error) {
	v, e := canonicalJSON(n)
	if e != nil {
		return "", e
	}
	s := v.(json.Number).String()
	if !Decimal(s) {
		return "", ErrInvalid
	}
	return s, nil
}

// canonicalJSON bounds numbers before JSONB can expand exponents. Quotas measure
// the compact, expanded decimal representation, never an arbitrarily short exponent.
func canonicalJSON(v any) (any, error) {
	switch n := v.(type) {
	case json.Number:
		s := string(n)
		if len(s) > 1024 {
			return nil, ErrInvalid
		}
		negative := strings.HasPrefix(s, "-")
		s = strings.TrimPrefix(s, "-")
		exponent := 0
		if i := strings.IndexAny(s, "eE"); i >= 0 {
			var e error
			exponent, e = strconv.Atoi(s[i+1:])
			if e != nil || exponent < -1024 || exponent > 1024 {
				return nil, ErrInvalid
			}
			s = s[:i]
		}
		point := len(s)
		if i := strings.IndexByte(s, '.'); i >= 0 {
			point = i
			s = s[:i] + s[i+1:]
		}
		point += exponent
		if point < 0 {
			s = "0." + strings.Repeat("0", -point) + s
		} else if point == 0 {
			s = "0." + s
		} else if point < len(s) {
			s = s[:point] + "." + s[point:]
		} else {
			s += strings.Repeat("0", point-len(s))
		}
		if strings.ContainsRune(s, '.') {
			s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		}
		s = strings.TrimLeft(s, "0")
		if s == "" {
			s = "0"
		} else if s[0] == '.' {
			s = "0" + s
		}
		if negative && s != "0" {
			s = "-" + s
		}
		return json.Number(s), nil
	case map[string]any:
		out := make(map[string]any, len(n))
		for k, v := range n {
			c, e := canonicalJSON(v)
			if e != nil {
				return nil, e
			}
			out[k] = c
		}
		return out, nil
	case []any:
		out := make([]any, len(n))
		for i, v := range n {
			c, e := canonicalJSON(v)
			if e != nil {
				return nil, e
			}
			out[i] = c
		}
		return out, nil
	default:
		return v, nil
	}
}
