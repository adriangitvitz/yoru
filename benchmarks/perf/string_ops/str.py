words = ["hello", "world", "foo", "bar", "baz"]
last = ""
for _ in range(10000):
    joined = "-".join(words)
    parts = joined.split("-")
    replaced = joined.replace("foo", "qux")
    last = replaced.upper()
print(f"result = {last}")
