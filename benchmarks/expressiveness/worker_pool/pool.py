import threading
from queue import Queue


def square(n):
    return n * n


def worker(jobs, results):
    while True:
        item = jobs.get()
        if item is None:
            break
        results.put(square(item))
        jobs.task_done()


def main():
    num_jobs = 10
    num_workers = 4

    jobs = Queue()
    results = Queue()

    # Start workers
    threads = []
    for _ in range(num_workers):
        t = threading.Thread(target=worker, args=(jobs, results))
        t.start()
        threads.append(t)

    # Send jobs
    for i in range(1, num_jobs + 1):
        jobs.put(i)

    # Wait for all jobs to be processed
    jobs.join()

    # Stop workers
    for _ in range(num_workers):
        jobs.put(None)
    for t in threads:
        t.join()

    # Collect results
    total = 0
    count = 0
    while not results.empty():
        total += results.get()
        count += 1

    print(f"Processed {count} jobs")
    print(f"Sum of squares: {total}")


if __name__ == "__main__":
    main()
