package openui

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
)

var reEmail = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// isEmpty reports whether a field was left blank.
func isEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}
	return false
}

// Validate checks a field's value against its rules (§5.4), such as
// {"required": true, "maxLength": 80}, and returns what to tell the user, or
// "" for a valid value.
func Validate(value any, rules map[string]any) string {
	rule := func(name string) (any, bool) {
		v := rules[name]
		return v, v != nil && v != false
	}
	if isEmpty(value) {
		if _, ok := rule("required"); ok {
			return "This field is required"
		}
		return ""
	}
	s, isText := value.(string)
	n, isNumber := value.(float64)
	if !isNumber {
		n = parseFloat(toString(value))
	}
	if _, ok := rule("email"); ok && !reEmail.MatchString(s) {
		return "Please enter a valid email"
	}
	if _, ok := rule("url"); ok {
		if u, err := url.Parse(s); err != nil || u.Scheme == "" || u.Host == "" {
			return "Please enter a valid URL"
		}
	}
	if _, ok := rule("numeric"); ok && (math.IsNaN(n) || isText && trim(s) == "" || !isText && !isNumber) {
		return "Must be a number"
	}
	if v, ok := rule("min"); ok && n < toNumber(v) {
		return "Must be at least " + toString(v)
	}
	if v, ok := rule("max"); ok && n > toNumber(v) {
		return "Must be no more than " + toString(v)
	}
	length := float64(stringLength(s))
	if v, ok := rule("minLength"); ok && isText && length < toNumber(v) {
		return fmt.Sprintf("Must be at least %s characters", toString(v))
	}
	if v, ok := rule("maxLength"); ok && isText && length > toNumber(v) {
		return fmt.Sprintf("Must be no more than %s characters", toString(v))
	}
	if v, ok := rule("pattern"); ok && isText {
		if re, err := regexp.Compile(toString(v)); err == nil && !re.MatchString(s) {
			return "Invalid format"
		}
	}
	return ""
}
