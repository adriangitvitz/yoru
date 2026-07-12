data = list(range(10000))

# map: double each element
doubled = list(map(lambda x: x * 2, data))

# filter: keep evens
evens = list(filter(lambda x: x % 2 == 0, doubled))

# reduce: sum all
from functools import reduce
total = reduce(lambda acc, x: acc + x, evens, 0)

print(f"total = {total}")
