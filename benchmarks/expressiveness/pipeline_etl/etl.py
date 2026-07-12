from typing import Iterator


def source(events: list[int]) -> Iterator[int]:
    """Source stage: yield events."""
    yield from events


def filter_nonzero(stream: Iterator[int]) -> Iterator[int]:
    """Filter stage: remove zero events."""
    for e in stream:
        if e != 0:
            yield e


def aggregate(events: list[int]) -> dict:
    """Aggregate stage: tally revenue vs losses."""
    result = {"revenue": 0, "losses": 0, "rev_count": 0, "loss_count": 0}
    for e in events:
        if e > 0:
            result["revenue"] += e
            result["rev_count"] += 1
        else:
            result["losses"] += abs(e)
            result["loss_count"] += 1
    return result


def main():
    raw = [100, -30, 0, 200, -50, 0, 125, 0]

    # Build pipeline: source -> filter -> collect
    pipeline = source(raw)
    filtered = list(filter_nonzero(pipeline))
    print(f"Filtered events: {len(filtered)}")

    # Aggregate
    result = aggregate(filtered)
    net = result["revenue"] - result["losses"]

    print(
        f"Revenue: {result['revenue']} ({result['rev_count']} events) | "
        f"Losses: {result['losses']} ({result['loss_count']} events) | "
        f"Net: {net}"
    )


if __name__ == "__main__":
    main()
