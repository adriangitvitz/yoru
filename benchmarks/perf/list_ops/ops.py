data = list(range(10000))

doubled = list(map(lambda x: x * 2, data))

evens = list(filter(lambda x: x % 2 == 0, doubled))

from functools import reduce
total = reduce(lambda acc, x: acc + x, evens, 0)

print(f"total = {total}")
