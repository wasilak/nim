// Package plist reads and writes XML property lists with encoding/xml.
// Values map to Go as: dict → map[string]any, array → []any, string →
// string, integer → int64, real → float64, true/false → bool, data → Data,
// date → time.Time.
package plist

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Data is a <data> value (raw bytes).
type Data []byte

// Decode parses an XML plist and returns its root value.
func Decode(data []byte) (any, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "plist" {
			for {
				tok, err := d.Token()
				if err != nil {
					return nil, fmt.Errorf("plist: %w", err)
				}
				if se, ok := tok.(xml.StartElement); ok {
					return decodeValue(d, se)
				}
				if ee, ok := tok.(xml.EndElement); ok && ee.Name.Local == "plist" {
					return nil, nil
				}
			}
		}
	}
}

// decodeValue decodes the element se (already read).
func decodeValue(d *xml.Decoder, se xml.StartElement) (any, error) {
	switch se.Name.Local {
	case "dict":
		m := map[string]any{}
		key := ""
		for {
			tok, err := d.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "key" {
					if key, err = text(d); err != nil {
						return nil, err
					}
					continue
				}
				v, err := decodeValue(d, t)
				if err != nil {
					return nil, err
				}
				m[key] = v
			case xml.EndElement:
				return m, nil
			}
		}
	case "array":
		list := []any{}
		for {
			tok, err := d.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				v, err := decodeValue(d, t)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			case xml.EndElement:
				return list, nil
			}
		}
	case "true", "false":
		if err := d.Skip(); err != nil {
			return nil, err
		}
		return se.Name.Local == "true", nil
	}
	s, err := text(d)
	if err != nil {
		return nil, err
	}
	switch se.Name.Local {
	case "string":
		return s, nil
	case "integer":
		return strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	case "real":
		return strconv.ParseFloat(strings.TrimSpace(s), 64)
	case "data":
		b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
		return Data(b), err
	case "date":
		return time.Parse(time.RFC3339, strings.TrimSpace(s))
	}
	return nil, fmt.Errorf("plist: unknown element <%s>", se.Name.Local)
}

// text reads character data up to the end of the current element.
func text(d *xml.Decoder) (string, error) {
	var b strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			return b.String(), nil
		}
	}
}

// Encode writes v as an XML plist document. Map keys are sorted.
func Encode(v any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	if err := encodeValue(&b, v, 0); err != nil {
		return nil, err
	}
	b.WriteString("</plist>\n")
	return b.Bytes(), nil
}

func encodeValue(w io.Writer, v any, depth int) error {
	ind := strings.Repeat("\t", depth)
	esc := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	switch t := v.(type) {
	case map[string]any:
		fmt.Fprintf(w, "%s<dict>\n", ind)
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			fmt.Fprintf(w, "%s\t<key>%s</key>\n", ind, esc(k))
			if err := encodeValue(w, t[k], depth+1); err != nil {
				return err
			}
		}
		fmt.Fprintf(w, "%s</dict>\n", ind)
	case []any:
		fmt.Fprintf(w, "%s<array>\n", ind)
		for _, e := range t {
			if err := encodeValue(w, e, depth+1); err != nil {
				return err
			}
		}
		fmt.Fprintf(w, "%s</array>\n", ind)
	case []string:
		list := make([]any, len(t))
		for i, s := range t {
			list[i] = s
		}
		return encodeValue(w, list, depth)
	case string:
		fmt.Fprintf(w, "%s<string>%s</string>\n", ind, esc(t))
	case bool:
		if t {
			fmt.Fprintf(w, "%s<true/>\n", ind)
		} else {
			fmt.Fprintf(w, "%s<false/>\n", ind)
		}
	case int:
		fmt.Fprintf(w, "%s<integer>%d</integer>\n", ind, t)
	case int64:
		fmt.Fprintf(w, "%s<integer>%d</integer>\n", ind, t)
	case float64:
		fmt.Fprintf(w, "%s<real>%s</real>\n", ind, strconv.FormatFloat(t, 'g', -1, 64))
	case Data:
		fmt.Fprintf(w, "%s<data>%s</data>\n", ind, base64.StdEncoding.EncodeToString(t))
	case time.Time:
		fmt.Fprintf(w, "%s<date>%s</date>\n", ind, t.UTC().Format(time.RFC3339))
	default:
		return fmt.Errorf("plist: cannot encode %T", v)
	}
	return nil
}
