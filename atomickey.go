package goxslt

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// atomicKey returns a string that is the same for two atomic values if and
// only if they are equal. Values whose types cannot be compared, such as 4 and
// "4", are different; xs:untypedAtomic and xs:anyURI count as xs:string. NaN
// is equal to itself. A node stands for its string value.
func atomicKey(item goxpath.Item) string {
	switch t := item.(type) {
	case string, goxpath.XSString, goxpath.XSUntypedAtomic, goxpath.XSAnyURI, goxml.XMLNode:
		return "string:" + goxpath.ItemStringvalue(item)
	case bool:
		return "boolean:" + strconv.FormatBool(t)
	case int:
		return "number:" + strconv.Itoa(t)
	case goxpath.XSInteger:
		return "number:" + strconv.Itoa(t.V)
	case goxpath.XSDateTime:
		return "dateTime:" + instantKey(time.Time(t))
	case goxpath.XSDate:
		return "date:" + instantKey(time.Time(t))
	case goxpath.XSTime:
		return "time:" + instantKey(time.Time(t))
	case goxpath.XSDuration:
		// The different ways to write a duration, such as P1Y and P12M.
		months := t.Years*12 + t.Months
		seconds := float64(t.Days*86400+t.Hours*3600+t.Minutes*60) + t.Seconds
		if t.Negative {
			months, seconds = -months, -seconds
		}
		return fmt.Sprintf("duration:%d:%s", months, floatKey(seconds))
	case goxpath.XSQName:
		return "QName:{" + t.Namespace + "}" + t.Localname
	}
	if f, ok := goxpath.ToFloat64(item); ok {
		return "number:" + floatKey(f)
	}
	return fmt.Sprintf("%T:%s", item, goxpath.ItemStringvalue(item))
}

// floatKey formats whole numbers exactly and like integers.
func floatKey(f float64) string {
	if f == 0 {
		return "0" // also for -0
	}
	if f == math.Trunc(f) && !math.IsInf(f, 0) {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func instantKey(t time.Time) string {
	return fmt.Sprintf("%d.%d", t.Unix(), t.Nanosecond())
}

func isNaN(item goxpath.Item) bool {
	f, ok := goxpath.ToFloat64(item)
	return ok && math.IsNaN(f)
}

// flattenArrays replaces the arrays in seq by their members, as atomization
// does.
func flattenArrays(seq goxpath.Sequence) goxpath.Sequence {
	var flat goxpath.Sequence
	for _, item := range seq {
		if arr, ok := item.(*goxpath.XPathArray); ok {
			for _, member := range arr.Members {
				flat = append(flat, flattenArrays(member)...)
			}
			continue
		}
		flat = append(flat, item)
	}
	return flat
}
