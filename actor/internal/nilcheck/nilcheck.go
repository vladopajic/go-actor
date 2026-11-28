// Package nilcheck detects nil values passed through interfaces.
package nilcheck

import "reflect"

// IsNil reports whether value is nil or holds a typed nil.
func IsNil(value any) bool {
	v := reflect.ValueOf(value)
	switch v.Kind() { //nolint:exhaustive // Only nil-capable kinds need special handling.
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
