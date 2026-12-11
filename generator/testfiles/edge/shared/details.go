// Package shared holds structs that the fixtures of edge use from another package.
package shared

// Details has two fields with json:"-" only.
type Details struct {
	First  string `json:"-"`
	Second string `json:"-"`
}
