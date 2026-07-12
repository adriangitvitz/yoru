package main

import "fmt"

func main() {
	data := make([]int, 10000)
	for i := range data {
		data[i] = i
	}

	// map: double each element
	doubled := make([]int, len(data))
	for i, v := range data {
		doubled[i] = v * 2
	}

	// filter: keep evens
	evens := make([]int, 0, len(doubled))
	for _, v := range doubled {
		if v%2 == 0 {
			evens = append(evens, v)
		}
	}

	// reduce: sum all
	total := 0
	for _, v := range evens {
		total += v
	}

	fmt.Printf("total = %d\n", total)
}
