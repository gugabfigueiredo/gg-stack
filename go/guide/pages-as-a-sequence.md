# Pages as a sequence

*Valid.*

- **Problem.** A list comes in pages. Every caller that asks for them repeats the same loop, takes the first page or half of them for the whole list, or never ends because it is sent back to a page it has had.
- **Fits** reading a list from start to end, whoever hands it out: another system, a database, a file read in blocks. Not work that must resume halfway after a crash: that needs the position, so ask for the pages yourself and save it.
- **Costs** an error that shows up in the middle of a loop, after items were already used.

**The caller ranges over items; the error is the last value.** The cursor says where the next page starts: a token, the last id, an offset. One seen before is an error.
[patterns/pages/pages.go:42](../patterns/pages/pages.go#L42)
```go
if seen[page.Next] {
	yield(none, fmt.Errorf("%w at cursor %q", ErrStalled, page.Next))
	return
}
```

## Ask first

| Question | Why it matters |
|---|---|
| How does it say that there is no more? | an empty page can come before the end |
| Can a cursor expire? | a slow reader has to start over |
| Does the order stay put while we read? | otherwise items come twice or are missed |

## Outcomes

| Outcome | Means | Do |
|---|---|---|
| `item` | the next one, in the order the source gives them | use it, and stop the loop whenever you have enough |
| `err` | a page couldn't be read; the items so far are only the start of the list | stop, and hand on the error; drop the items if only a whole list is of use |
| `ErrStalled` | the source gave a cursor it had given before | the same, and don't try again at once: the source is at fault |

A loop that ends without an error has seen the whole list.

## Yours to decide

- **What marks the last page.** The function that fetches a page gives an empty `Next` only there. An empty page with a cursor isn't the last; "there is more" without a cursor is an error.
- **Whether part of a list is of use.** Half a list looks like a whole one, so whoever returns it returns nothing with the error, or says that it is a part.
- **What happens when the list changes while it is read.** An item can then come twice or be missed. Ask for an order that doesn't move, such as by id, and skip ids seen before if twice does harm.
- **What the project has already.** Keep its own page size, filters and way of asking. Nothing has to call `All`.

## In use

**Whoever needs the whole list gets all of it or an error.**
[patterns/pages/example_test.go:15](../patterns/pages/example_test.go#L15)
```go
func wholeList(songs iter.Seq2[string, error]) ([]string, error) {
	var list []string
	for song, err := range songs {
		if err != nil {
			return nil, err
		}
		list = append(list, song)
	}
	return list, nil
}
```

**Whoever needs one item stops there, and no further page is asked for.** "Not found" counts only when the loop ended without an error.
[patterns/pages/example_test.go:26](../patterns/pages/example_test.go#L26)
```go
func firstMatch(songs iter.Seq2[string, error], prefix string) (string, bool, error) {
	for song, err := range songs {
		if err != nil {
			return "", false, err
		}
		if strings.HasPrefix(song, prefix) {
			return song, true, nil
		}
	}
	return "", false, nil
}
```
