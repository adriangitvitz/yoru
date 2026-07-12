package main

import (
	"fmt"
	"sync"
)

type Result struct {
	Value int
}

func square(n int) int {
	return n * n
}

func worker(id int, jobs <-chan int, results chan<- Result, wg *sync.WaitGroup) {
	defer wg.Done()
	for n := range jobs {
		results <- Result{Value: square(n)}
	}
}

func main() {
	numJobs := 10
	numWorkers := 4

	jobs := make(chan int, numJobs)
	results := make(chan Result, numJobs)

	var wg sync.WaitGroup

	// Start workers
	for i := range numWorkers {
		wg.Add(1)
		go worker(i, jobs, results, &wg)
	}

	// Send jobs
	for i := 1; i <= numJobs; i++ {
		jobs <- i
	}
	close(jobs)

	// Wait for workers to finish, then close results
	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results
	total := 0
	count := 0
	for r := range results {
		total += r.Value
		count++
	}

	fmt.Printf("Processed %d jobs\n", count)
	fmt.Printf("Sum of squares: %d\n", total)
}
