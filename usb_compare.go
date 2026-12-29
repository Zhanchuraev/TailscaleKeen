package main

import (
	"context"
	"time"
)

// Compare only visible entries. A matching name and length are insufficient:
// compare the bytes for matching files and re-read both indices afterwards.
// This is a difference report, not a prediction of which conflict policy wins.
func usbCompareTrees(ctx context.Context, remote, local usbSnapshotReader, source, destination usbSnapshotIndex) (M, error) {
	other := make(map[string]usbSnapshotEntry, len(destination.Entries))
	for _, e := range destination.Entries {
		other[e.Name] = e
	}
	rows := []M{}
	same := 0
	// Reserve part of the 40-second preview for rechecking both indexes.
	// An unchecked file must not be reported as identical or as a conflict.
	compare, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	unchecked := 0
	for _, entry := range source.Entries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		prev, ok := other[entry.Name]
		delete(other, entry.Name)
		op := "remote"
		switch {
		case !ok:
		case entry.Directory != prev.Directory:
			op = "type"
		case entry.Directory:
			same++
			continue
		case entry.Size != prev.Size:
			op = "different"
		default:
			var incoming, existing string
			var e error
			if compare.Err() == nil {
				incoming, e = usbExchangeDigest(compare, remote, entry)
				if e == nil {
					existing, e = usbExchangeDigest(compare, local, prev)
				}
			}
			if compare.Err() != nil {
				op = "unchecked"
				unchecked++
				break
			}
			if e != nil {
				return nil, e
			}
			if incoming == existing {
				same++
				continue
			}
			op = "different"
		}
		rows = append(rows, M{"name": entry.Name, "kind": op, "remote": entry.Size, "local": prev.Size})
	}
	for _, entry := range destination.Entries {
		if _, ok := other[entry.Name]; ok {
			rows = append(rows, M{"name": entry.Name, "kind": "local", "local": entry.Size})
		}
	}
	for _, pair := range []struct {
		reader   usbSnapshotReader
		previous usbSnapshotIndex
	}{{remote, source}, {local, destination}} {
		now, e := pair.reader.index(ctx)
		if e != nil || now.revision() != pair.previous.revision() || ctx.Err() != nil {
			return nil, E("usb_changed", 409)
		}
	}
	return M{"same": same, "differences": rows, "unchecked": unchecked}, nil
}
