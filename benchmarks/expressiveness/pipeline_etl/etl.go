package main

import "fmt"

type Event struct {
	Amount int
}

type AggResult struct {
	Revenue   int
	Losses    int
	RevCount  int
	LossCount int
}

// source stage: produces events
func source(events []int) <-chan Event {
	out := make(chan Event)
	go func() {
		for _, e := range events {
			out <- Event{Amount: e}
		}
		close(out)
	}()
	return out
}

// filter stage: removes zero events
func filterNonZero(in <-chan Event) <-chan Event {
	out := make(chan Event)
	go func() {
		for e := range in {
			if e.Amount != 0 {
				out <- e
			}
		}
		close(out)
	}()
	return out
}

func main() {
	raw := []int{100, -30, 0, 200, -50, 0, 125, 0}

	// Build pipeline: source -> filter -> aggregate
	events := source(raw)
	filtered := filterNonZero(events)

	// Count filtered events (need to tee the channel)
	var filteredEvents []Event
	for e := range filtered {
		filteredEvents = append(filteredEvents, e)
	}
	fmt.Printf("Filtered events: %d\n", len(filteredEvents))

	// Aggregate
	result := AggResult{}
	for _, e := range filteredEvents {
		if e.Amount > 0 {
			result.Revenue += e.Amount
			result.RevCount++
		} else {
			result.Losses += -e.Amount
			result.LossCount++
		}
	}
	net := result.Revenue - result.Losses

	fmt.Printf("Revenue: %d (%d events) | Losses: %d (%d events) | Net: %d\n",
		result.Revenue, result.RevCount, result.Losses, result.LossCount, net)
}
