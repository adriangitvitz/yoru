package main

import (
	"fmt"
	"strings"
)

func main() {
	words := []string{"hello", "world", "foo", "bar", "baz"}
	var last string
	for range 10000 {
		joined := strings.Join(words, "-")
		_ = strings.Split(joined, "-")
		replaced := strings.ReplaceAll(joined, "foo", "qux")
		last = strings.ToUpper(replaced)
	}
	fmt.Printf("result = %s\n", last)
}
