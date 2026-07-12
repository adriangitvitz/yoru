package main

import "fmt"

func main() {
	total := 0
	for i := 1; i <= 1000000; i++ {
		total += i
	}
	fmt.Printf("sum = %d\n", total)
}
