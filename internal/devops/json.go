package devops

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/bailicode/saber/internal/cli"
)

type objectMember struct {
	Key   string
	Value any
}

// orderedObject preserves original JSON/YAML object key insertion order while allowing
// fast lookups and deterministic recursive sorting when --sort-keys is requested.
type orderedObject struct {
	Members []objectMember
	index   map[string]int
}

func newOrderedObject() *orderedObject {
	return &orderedObject{
		index: make(map[string]int),
	}
}

func (o *orderedObject) set(key string, val any) {
	if o.index == nil {
		o.index = make(map[string]int, len(o.Members))
		for i, m := range o.Members {
			o.index[m.Key] = i
		}
	}
	if idx, exists := o.index[key]; exists {
		o.Members[idx].Value = val
		return
	}
	o.index[key] = len(o.Members)
	o.Members = append(o.Members, objectMember{Key: key, Value: val})
}

func (o *orderedObject) get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	if o.index != nil {
		if idx, exists := o.index[key]; exists {
			return o.Members[idx].Value, true
		}
		return nil, false
	}
	for _, m := range o.Members {
		if m.Key == key {
			return m.Value, true
		}
	}
	return nil, false
}

func (o *orderedObject) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("null"), nil
	}
	var buf bytes.Buffer
	encodeLosslessJSON(&buf, o, "", 0, true, false)
	return buf.Bytes(), nil
}

type jsonValidateResult struct {
	Valid  bool   `json:"valid"`
	Format string `json:"format"`
	Error  string `json:"error,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

// NewJSONCmd builds the `saber json` formatter, minifier, path query, validator, and YAML converter command.
func NewJSONCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		filePath string
		indent   int
		sortKeys bool
		compact  bool
		getPath  string
		rawOut   bool
		toYAML   bool
		fromYAML bool
		validate bool
	)

	cmd := &cobra.Command{
		Use:   "json [input|-]",
		Short: "Format, minify, query, validate JSON and convert to/from YAML",
		Long: "Terminal & pipe JSON toolkit preserving 64-bit snowflake integer precision via json.Number. " +
			"Supports pretty-printing, minification, dot/bracket path queries (e.g. data.items[0].id, items.#), " +
			"raw scalar extraction (-r), syntax validation, and lossless JSON <-> YAML conversion.",
		Example: "  echo '{\"id\":1872509384759283713,\"b\":1,\"a\":2}' | saber json --sort-keys\n" +
			"  saber json -f config.json -g data.items[0].id -r\n" +
			"  saber json '{\"items\":[\"x\",\"y\"]}' -g 'items.#' -r\n" +
			"  saber json -f app.json --to-yaml\n" +
			"  saber json --from-yaml -f config.yaml\n" +
			"  saber json --validate -f payload.json",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if indent < 0 || indent > 32 {
				return cli.NewExitErrorf(cli.ExitUsage, "--indent must be between 0 and 32, got %d", indent)
			}
			if filePath != "" && len(args) > 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "cannot specify both --file and positional input argument")
			}

			rawBytes, err := readJSONCommandInput(filePath, args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			if filePath == "" && len(args) > 0 && args[0] != "-" {
				if fileData, ok := positionalArgAsFile(args[0], fromYAML); ok {
					opts.Debugf(cmd.ErrOrStderr(), "json positional %q treated as file path", args[0])
					rawBytes = fileData
				}
			}
			cleanBytes := bytes.TrimPrefix(rawBytes, []byte("\xef\xbb\xbf"))

			formatName := "json"
			if fromYAML {
				formatName = "yaml"
			}
			opts.Debugf(cmd.ErrOrStderr(), "json input_format=%s bytes=%d query=%q", formatName, len(cleanBytes), getPath)

			var (
				parsed  any
				line    int
				col     int
				parseEr error
			)
			if fromYAML {
				parsed, line, col, parseEr = parseYAMLValueLossless(cleanBytes)
			} else {
				parsed, line, col, parseEr = parseJSONWithPosition(cleanBytes)
			}

			out := cmd.OutOrStdout()
			if validate {
				if parseEr != nil {
					if opts != nil && opts.JSON {
						_ = cli.WriteJSON(out, jsonValidateResult{
							Valid:  false,
							Format: formatName,
							Error:  parseEr.Error(),
							Line:   line,
							Column: col,
						})
					}
					return cli.NewExitErrorf(cli.ExitError, "%v", parseEr)
				}
				if opts != nil && opts.JSON {
					return cli.WriteJSON(out, jsonValidateResult{
						Valid:  true,
						Format: formatName,
					})
				}
				return nil
			}

			if parseEr != nil {
				return cli.NewExitErrorf(cli.ExitError, "%v", parseEr)
			}

			targetVal := parsed
			if cmd.Flags().Changed("get") {
				targetVal, err = queryValueByPath(parsed, getPath)
				if err != nil {
					return cli.NewExitErrorf(cli.ExitError, "%v", err)
				}
			}

			if rawOut {
				switch v := targetVal.(type) {
				case string:
					_, err = fmt.Fprintln(out, v)
					return err
				case json.Number:
					_, err = fmt.Fprintln(out, string(v))
					return err
				case bool:
					_, err = fmt.Fprintln(out, strconv.FormatBool(v))
					return err
				case nil:
					_, err = fmt.Fprintln(out, "null")
					return err
				}
			}

			if toYAML {
				return writeLosslessYAML(out, targetVal, sortKeys)
			}

			return writeOrderedJSON(out, targetVal, indent, compact, sortKeys)
		},
	}

	f := cmd.Flags()
	f.StringVarP(&filePath, "file", "f", "", "Read JSON/YAML input from file path ('-' for stdin)")
	f.IntVar(&indent, "indent", 2, "Indentation spaces for pretty-printed JSON (0..32)")
	f.BoolVar(&sortKeys, "sort-keys", false, "Sort object keys recursively in lexicographical order")
	f.BoolVarP(&compact, "compact", "c", false, "Output single-line minified JSON")
	f.StringVarP(&getPath, "get", "g", "", "Extract value at dot/bracket path (e.g. data.items[0].id, items.#)")
	f.BoolVarP(&rawOut, "raw", "r", false, "Output raw unquoted string/number/bool scalars (jq -r style)")
	f.BoolVar(&toYAML, "to-yaml", false, "Convert output to clean 2-space indented YAML")
	f.BoolVarP(&fromYAML, "from-yaml", "y", false, "Parse input as YAML instead of JSON")
	f.BoolVar(&validate, "validate", false, "Validate input syntax only without printing document")

	cmd.MarkFlagsMutuallyExclusive("compact", "to-yaml")
	return cmd
}

func readJSONCommandInput(filePath string, args []string, in io.Reader) ([]byte, error) {
	if filePath != "" && filePath != "-" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, cli.NewExitErrorf(cli.ExitError, "read file %q: %v", filePath, err)
		}
		return data, nil
	}
	if filePath == "-" {
		return cli.ReadInputArgOrStdin([]string{"-"}, in)
	}
	return cli.ReadInputArgOrStdin(args, in)
}

// positionalArgAsFile lets `saber json config.json` read a file when the positional argument
// is not itself a valid JSON literal (or, in YAML mode, is a single-line token) and names an
// existing regular file. Literal JSON input always wins so `saber json '{"a":1}'` is unambiguous.
func positionalArgAsFile(arg string, yamlMode bool) ([]byte, bool) {
	if arg == "" || strings.ContainsAny(arg, "\r\n") {
		return nil, false
	}
	if !yamlMode {
		if _, err := parseJSONValueLossless([]byte(arg)); err == nil {
			return nil, false
		}
	} else if strings.Contains(arg, ": ") || strings.HasPrefix(strings.TrimSpace(arg), "{") || strings.HasPrefix(strings.TrimSpace(arg), "[") {
		return nil, false
	}
	info, err := os.Stat(arg)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := os.ReadFile(arg)
	if err != nil {
		return nil, false
	}
	return data, true
}

func parseJSONValueLossless(data []byte) (any, error) {
	val, _, _, err := parseJSONWithPosition(data)
	return val, err
}

func parseJSONWithPosition(data []byte) (any, int, int, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, 1, 1, fmt.Errorf("invalid JSON at line 1, column 1: empty input")
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	val, err := decodeNextJSONValue(dec)
	if err != nil {
		line, col := jsonErrorLineCol(data, dec.InputOffset(), err)
		return nil, line, col, fmt.Errorf("invalid JSON at line %d, column %d: %w", line, col, err)
	}

	// Ensure no trailing non-whitespace tokens remain after the root value.
	if extraTok, err := dec.Token(); !errors.Is(err, io.EOF) {
		line, col := jsonErrorLineCol(data, dec.InputOffset(), err)
		if err != nil {
			return nil, line, col, fmt.Errorf("invalid trailing JSON at line %d, column %d: %w", line, col, err)
		}
		return nil, line, col, fmt.Errorf("invalid trailing JSON token %v at line %d, column %d", extraTok, line, col)
	}

	return val, 0, 0, nil
}

func decodeNextJSONValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return decodeJSONFromToken(dec, tok)
}

func decodeJSONFromToken(dec *json.Decoder, tok json.Token) (any, error) {
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return tok, nil
	}

	switch delim {
	case '{':
		obj := newOrderedObject()
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			keyStr, ok := keyTok.(string)
			if !ok {
				return nil, fmt.Errorf("expected object key string, got %T", keyTok)
			}
			val, err := decodeNextJSONValue(dec)
			if err != nil {
				return nil, err
			}
			obj.set(keyStr, val)
		}
		endTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if endDelim, ok := endTok.(json.Delim); !ok || endDelim != '}' {
			return nil, fmt.Errorf("expected closing '}', got %v", endTok)
		}
		return obj, nil

	case '[':
		arr := make([]any, 0)
		for dec.More() {
			elem, err := decodeNextJSONValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, elem)
		}
		endTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if endDelim, ok := endTok.(json.Delim); !ok || endDelim != ']' {
			return nil, fmt.Errorf("expected closing ']', got %v", endTok)
		}
		return arr, nil

	default:
		return nil, fmt.Errorf("unexpected delimiter %q", delim)
	}
}

func jsonErrorLineCol(data []byte, fallbackOffset int64, err error) (int, int) {
	offset := fallbackOffset
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) && synErr.Offset > 0 {
		offset = synErr.Offset
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) && typeErr.Offset > 0 {
		offset = typeErr.Offset
	}

	if offset < 0 {
		offset = 0
	}
	if int(offset) > len(data) {
		offset = int64(len(data))
	}

	// json.SyntaxError.Offset points to the byte immediately after the offending byte.
	pos := int(offset)
	if pos > 0 {
		pos--
	}

	line := 1
	lastNewline := -1
	for i := 0; i < pos && i < len(data); i++ {
		if data[i] == '\n' {
			line++
			lastNewline = i
		}
	}
	col := utf8.RuneCount(data[lastNewline+1:pos]) + 1
	if col < 1 {
		col = 1
	}
	return line, col
}

func encodeLosslessJSON(buf *bytes.Buffer, v any, indentStr string, depth int, compact, sortKeys bool) {
	pretty := !compact && indentStr != ""
	newlineAndIndent := func(d int) {
		buf.WriteByte('\n')
		for i := 0; i < d; i++ {
			buf.WriteString(indentStr)
		}
	}

	switch val := v.(type) {
	case nil:
		buf.WriteString("null")

	case bool:
		if val {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}

	case json.Number:
		s := string(val)
		if s == "" {
			buf.WriteByte('0')
		} else {
			buf.WriteString(s)
		}

	case string:
		writeUnescapedHTMLJSONString(buf, val)

	case []any:
		if len(val) == 0 {
			buf.WriteString("[]")
			return
		}
		buf.WriteByte('[')
		for i, elem := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				newlineAndIndent(depth + 1)
			} else if !compact {
				// indent == 0 without --compact still uses newlines
				buf.WriteByte('\n')
			}
			encodeLosslessJSON(buf, elem, indentStr, depth+1, compact, sortKeys)
		}
		if pretty {
			newlineAndIndent(depth)
		} else if !compact {
			buf.WriteByte('\n')
		}
		buf.WriteByte(']')

	case *orderedObject:
		if val == nil || len(val.Members) == 0 {
			buf.WriteString("{}")
			return
		}
		members := val.Members
		if sortKeys {
			members = make([]objectMember, len(val.Members))
			copy(members, val.Members)
			sort.Slice(members, func(i, j int) bool {
				return members[i].Key < members[j].Key
			})
		}
		buf.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				newlineAndIndent(depth + 1)
			} else if !compact {
				buf.WriteByte('\n')
			}
			writeUnescapedHTMLJSONString(buf, m.Key)
			if compact {
				buf.WriteByte(':')
			} else {
				buf.WriteString(": ")
			}
			encodeLosslessJSON(buf, m.Value, indentStr, depth+1, compact, sortKeys)
		}
		if pretty {
			newlineAndIndent(depth)
		} else if !compact {
			buf.WriteByte('\n')
		}
		buf.WriteByte('}')

	default:
		var tmp bytes.Buffer
		enc := json.NewEncoder(&tmp)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(val)
		buf.Write(bytes.TrimSuffix(tmp.Bytes(), []byte("\n")))
	}
}

func writeUnescapedHTMLJSONString(buf *bytes.Buffer, s string) {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b := tmp.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	buf.Write(b)
}

// --- Lossless YAML <-> JSON AST conversion ---

func parseYAMLValueLossless(data []byte) (any, int, int, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, 1, 1, fmt.Errorf("invalid YAML at line 1, column 1: empty input")
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		line := extractYAMLErrorLine(err)
		return nil, line, 1, fmt.Errorf("invalid YAML: %w", err)
	}

	// Ensure there are no malformed trailing YAML documents in the stream.
	var extra yaml.Node
	if err := dec.Decode(&extra); err != nil && !errors.Is(err, io.EOF) {
		line := extractYAMLErrorLine(err)
		return nil, line, 1, fmt.Errorf("invalid YAML: %w", err)
	}

	val, err := yamlNodeToLosslessValue(&doc, make(map[*yaml.Node]bool))
	if err != nil {
		return nil, doc.Line, doc.Column, fmt.Errorf("convert YAML to JSON: %w", err)
	}
	return val, 0, 0, nil
}

func extractYAMLErrorLine(err error) int {
	if err == nil {
		return 1
	}
	msg := err.Error()
	idx := strings.Index(msg, "line ")
	if idx < 0 {
		return 1
	}
	rest := msg[idx+5:]
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return 1
	}
	n, convErr := strconv.Atoi(rest[:end])
	if convErr != nil || n < 1 {
		return 1
	}
	return n
}

func yamlNodeToLosslessValue(n *yaml.Node, activeAliases map[*yaml.Node]bool) (any, error) {
	if n == nil {
		return nil, nil
	}

	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			return nil, nil
		}
		return yamlNodeToLosslessValue(n.Content[0], activeAliases)

	case yaml.AliasNode:
		if n.Alias == nil {
			return nil, nil
		}
		if activeAliases[n.Alias] {
			return nil, fmt.Errorf("cyclic YAML alias at line %d", n.Line)
		}
		activeAliases[n.Alias] = true
		val, err := yamlNodeToLosslessValue(n.Alias, activeAliases)
		delete(activeAliases, n.Alias)
		return val, err

	case yaml.SequenceNode:
		arr := make([]any, 0, len(n.Content))
		for _, child := range n.Content {
			v, err := yamlNodeToLosslessValue(child, activeAliases)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil

	case yaml.MappingNode:
		obj := newOrderedObject()
		// First collect any YAML merge keys (<<) so explicit keys take precedence over merged defaults.
		var explicitPairs [][2]*yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			kNode := n.Content[i]
			vNode := n.Content[i+1]
			if kNode.Kind == yaml.ScalarNode && kNode.ShortTag() == "!!merge" && kNode.Value == "<<" {
				if err := mergeYAMLNodeIntoObject(obj, vNode, activeAliases); err != nil {
					return nil, err
				}
				continue
			}
			explicitPairs = append(explicitPairs, [2]*yaml.Node{kNode, vNode})
		}
		for _, pair := range explicitPairs {
			keyStr, err := yamlKeyToString(pair[0], activeAliases)
			if err != nil {
				return nil, err
			}
			val, err := yamlNodeToLosslessValue(pair[1], activeAliases)
			if err != nil {
				return nil, err
			}
			obj.set(keyStr, val)
		}
		return obj, nil

	case yaml.ScalarNode:
		return yamlScalarToLosslessValue(n)

	default:
		return nil, nil
	}
}

func mergeYAMLNodeIntoObject(dst *orderedObject, src *yaml.Node, activeAliases map[*yaml.Node]bool) error {
	val, err := yamlNodeToLosslessValue(src, activeAliases)
	if err != nil {
		return err
	}
	switch m := val.(type) {
	case *orderedObject:
		for _, member := range m.Members {
			dst.set(member.Key, member.Value)
		}
	case []any:
		// In YAML merge spec `<<: [*a, *b]`, earlier maps in the list have higher priority than later ones.
		for i := len(m) - 1; i >= 0; i-- {
			subObj, ok := m[i].(*orderedObject)
			if !ok {
				return fmt.Errorf("YAML merge '<<' sequence element is not a mapping")
			}
			for _, member := range subObj.Members {
				dst.set(member.Key, member.Value)
			}
		}
	default:
		return fmt.Errorf("YAML merge '<<' target must be a mapping")
	}
	return nil
}

func yamlKeyToString(n *yaml.Node, activeAliases map[*yaml.Node]bool) (string, error) {
	v, err := yamlNodeToLosslessValue(n, activeAliases)
	if err != nil {
		return "", err
	}
	return stringifyArbitraryKey(v)
}

func stringifyArbitraryKey(v any) (string, error) {
	switch k := v.(type) {
	case string:
		return k, nil
	case json.Number:
		return string(k), nil
	case bool:
		return strconv.FormatBool(k), nil
	case nil:
		return "null", nil
	default:
		var buf bytes.Buffer
		encodeLosslessJSON(&buf, k, "", 0, true, true)
		return buf.String(), nil
	}
}

func yamlScalarToLosslessValue(n *yaml.Node) (any, error) {
	switch n.ShortTag() {
	case "!!null":
		return nil, nil

	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return nil, err
		}
		return b, nil

	case "!!int":
		clean := strings.ReplaceAll(strings.TrimSpace(n.Value), "_", "")
		if i64, err := strconv.ParseInt(clean, 0, 64); err == nil {
			return json.Number(strconv.FormatInt(i64, 10)), nil
		}
		if u64, err := strconv.ParseUint(clean, 0, 64); err == nil {
			return json.Number(strconv.FormatUint(u64, 10)), nil
		}
		bi := new(big.Int)
		if _, ok := bi.SetString(clean, 0); ok {
			return json.Number(bi.String()), nil
		}
		var fallback int64
		if err := n.Decode(&fallback); err != nil {
			return nil, err
		}
		return json.Number(strconv.FormatInt(fallback, 10)), nil

	case "!!float":
		var f float64
		if err := n.Decode(&f); err != nil {
			return nil, err
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("YAML float %q (NaN/Inf) cannot be represented in JSON at line %d", n.Value, n.Line)
		}
		clean := strings.ReplaceAll(strings.TrimSpace(n.Value), "_", "")
		// Preserve exact decimal literal if it is already a valid JSON number token.
		if isValidJSONNumberLiteral(clean) {
			return json.Number(clean), nil
		}
		return json.Number(strconv.FormatFloat(f, 'g', -1, 64)), nil

	case "!!timestamp":
		var tStr string
		if err := n.Decode(&tStr); err == nil && tStr != "" {
			return tStr, nil
		}
		return n.Value, nil

	default:
		var s string
		if err := n.Decode(&s); err != nil {
			return n.Value, nil
		}
		return s, nil
	}
}

func isValidJSONNumberLiteral(s string) bool {
	if s == "" {
		return false
	}
	var num json.Number
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&num); err != nil {
		return false
	}
	_, err := dec.Token()
	return errors.Is(err, io.EOF)
}

func writeLosslessYAML(w io.Writer, v any, sortKeys bool) error {
	node := losslessValueToYAMLNode(v, sortKeys)
	enc := yaml.NewEncoder(w)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		_ = enc.Close()
		return err
	}
	return enc.Close()
}

func losslessValueToYAMLNode(v any, sortKeys bool) *yaml.Node {
	switch val := v.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}

	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(val)}

	case json.Number:
		s := string(val)
		if isBase10Integer(s) {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: s}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: s}

	case string:
		var n yaml.Node
		n.SetString(val)
		return &n

	case []any:
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		seq.Content = make([]*yaml.Node, 0, len(val))
		for _, elem := range val {
			seq.Content = append(seq.Content, losslessValueToYAMLNode(elem, sortKeys))
		}
		return seq

	case *orderedObject:
		mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		if val == nil {
			return mapping
		}
		members := val.Members
		if sortKeys {
			members = make([]objectMember, len(val.Members))
			copy(members, val.Members)
			sort.Slice(members, func(i, j int) bool {
				return members[i].Key < members[j].Key
			})
		}
		mapping.Content = make([]*yaml.Node, 0, len(members)*2)
		for _, m := range members {
			var kNode yaml.Node
			kNode.SetString(m.Key)
			mapping.Content = append(mapping.Content, &kNode, losslessValueToYAMLNode(m.Value, sortKeys))
		}
		return mapping

	default:
		var n yaml.Node
		_ = n.Encode(val)
		return &n
	}
}

func isBase10Integer(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i++
		if i == len(s) {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// --- Dot & Bracket Path Query Engine (-g/--get) ---

type pathTokenKind int

const (
	pathTokenKeyOrIndex pathTokenKind = iota
	pathTokenBracketIndex
	pathTokenQuotedKey
	pathTokenLength
)

type pathToken struct {
	kind  pathTokenKind
	text  string
	index int
}

func queryValueByPath(root any, rawPath string) (any, error) {
	tokens, err := parseQueryPath(rawPath)
	if err != nil {
		return nil, err
	}

	cur := root
	for _, tok := range tokens {
		switch tok.kind {
		case pathTokenLength:
			switch container := cur.(type) {
			case []any:
				cur = json.Number(strconv.Itoa(len(container)))
			case *orderedObject:
				if literalVal, ok := container.get("#"); ok {
					cur = literalVal
				} else {
					return nil, fmt.Errorf("path %q not found: '#' array length requested on non-array object", rawPath)
				}
			default:
				return nil, fmt.Errorf("path %q not found: '#' array length requested on %s", rawPath, describeJSONType(cur))
			}

		case pathTokenBracketIndex:
			arr, ok := cur.([]any)
			if !ok {
				return nil, fmt.Errorf("path %q not found: cannot index %s with [%d]", rawPath, describeJSONType(cur), tok.index)
			}
			idx := tok.index
			if idx < 0 {
				idx = len(arr) + idx
			}
			if idx < 0 || idx >= len(arr) {
				return nil, fmt.Errorf("path %q not found: array index %d out of bounds (len %d)", rawPath, tok.index, len(arr))
			}
			cur = arr[idx]

		case pathTokenQuotedKey:
			obj, ok := cur.(*orderedObject)
			if !ok {
				return nil, fmt.Errorf("path %q not found: key %q requested on %s", rawPath, tok.text, describeJSONType(cur))
			}
			val, exists := obj.get(tok.text)
			if !exists {
				return nil, fmt.Errorf("path %q not found: missing key %q", rawPath, tok.text)
			}
			cur = val

		case pathTokenKeyOrIndex:
			switch container := cur.(type) {
			case *orderedObject:
				val, exists := container.get(tok.text)
				if !exists {
					return nil, fmt.Errorf("path %q not found: missing key %q", rawPath, tok.text)
				}
				cur = val
			case []any:
				idx, convErr := strconv.Atoi(tok.text)
				if convErr != nil {
					return nil, fmt.Errorf("path %q not found: expected numeric array index, got %q", rawPath, tok.text)
				}
				if idx < 0 {
					idx = len(container) + idx
				}
				if idx < 0 || idx >= len(container) {
					return nil, fmt.Errorf("path %q not found: array index %d out of bounds (len %d)", rawPath, idx, len(container))
				}
				cur = container[idx]
			default:
				return nil, fmt.Errorf("path %q not found: cannot traverse %q on %s", rawPath, tok.text, describeJSONType(cur))
			}
		}
	}

	return cur, nil
}

func describeJSONType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case *orderedObject:
		return "object"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func parseQueryPath(raw string) ([]pathToken, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "." || s == "$" {
		return nil, nil
	}
	if strings.HasPrefix(s, "$.") {
		s = s[2:]
	} else if strings.HasPrefix(s, "$[") {
		s = s[1:]
	} else if strings.HasPrefix(s, ".") {
		s = s[1:]
	}

	var tokens []pathToken
	i := 0
	for i < len(s) {
		switch s[i] {
		case '.':
			i++
			if i >= len(s) {
				return nil, fmt.Errorf("invalid query path %q: trailing '.'", raw)
			}

		case '[':
			i++ // consume '['
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			if i >= len(s) {
				return nil, fmt.Errorf("invalid query path %q: unclosed '['", raw)
			}

			if s[i] == '"' || s[i] == '\'' {
				quote := s[i]
				key, nextIdx, err := parseQuotedSegment(s, i, quote)
				if err != nil {
					return nil, fmt.Errorf("invalid query path %q: %w", raw, err)
				}
				i = nextIdx
				for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
					i++
				}
				if i >= len(s) || s[i] != ']' {
					return nil, fmt.Errorf("invalid query path %q: expected ']' after quoted key", raw)
				}
				i++ // consume ']'
				tokens = append(tokens, pathToken{kind: pathTokenQuotedKey, text: key})
			} else {
				closeIdx := strings.IndexByte(s[i:], ']')
				if closeIdx < 0 {
					return nil, fmt.Errorf("invalid query path %q: unclosed '['", raw)
				}
				inner := strings.TrimSpace(s[i : i+closeIdx])
				i += closeIdx + 1
				if inner == "" {
					return nil, fmt.Errorf("invalid query path %q: empty '[]'", raw)
				}
				if inner == "#" {
					tokens = append(tokens, pathToken{kind: pathTokenLength, text: "#"})
				} else if idx, convErr := strconv.Atoi(inner); convErr == nil {
					tokens = append(tokens, pathToken{kind: pathTokenBracketIndex, index: idx, text: inner})
				} else {
					tokens = append(tokens, pathToken{kind: pathTokenQuotedKey, text: inner})
				}
			}
			if i < len(s) && s[i] != '.' && s[i] != '[' {
				return nil, fmt.Errorf("invalid query path %q: expected '.' or '[' after ']'", raw)
			}

		case '"', '\'':
			key, nextIdx, err := parseQuotedSegment(s, i, s[i])
			if err != nil {
				return nil, fmt.Errorf("invalid query path %q: %w", raw, err)
			}
			i = nextIdx
			tokens = append(tokens, pathToken{kind: pathTokenQuotedKey, text: key})
			if i < len(s) && s[i] != '.' && s[i] != '[' {
				return nil, fmt.Errorf("invalid query path %q: expected '.' or '[' after quoted key", raw)
			}

		default:
			var sb strings.Builder
			escaped := false
			for i < len(s) {
				ch := s[i]
				if ch == '\\' {
					escaped = true
					if i+1 >= len(s) {
						return nil, fmt.Errorf("invalid query path %q: trailing '\\'", raw)
					}
					sb.WriteByte(s[i+1])
					i += 2
					continue
				}
				if ch == '.' || ch == '[' {
					break
				}
				sb.WriteByte(ch)
				i++
			}
			seg := sb.String()
			if seg == "#" && !escaped {
				tokens = append(tokens, pathToken{kind: pathTokenLength, text: "#"})
			} else if escaped {
				tokens = append(tokens, pathToken{kind: pathTokenQuotedKey, text: seg})
			} else {
				tokens = append(tokens, pathToken{kind: pathTokenKeyOrIndex, text: seg})
			}
		}
	}

	return tokens, nil
}

func parseQuotedSegment(s string, start int, quote byte) (string, int, error) {
	var sb strings.Builder
	i := start + 1
	for i < len(s) {
		ch := s[i]
		if ch == '\\' {
			if i+1 >= len(s) {
				return "", 0, fmt.Errorf("unterminated escape in quoted key")
			}
			next := s[i+1]
			switch next {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			default:
				sb.WriteByte(next)
			}
			i += 2
			continue
		}
		if ch == quote {
			return sb.String(), i + 1, nil
		}
		sb.WriteByte(ch)
		i++
	}
	return "", 0, fmt.Errorf("unterminated %c in quoted key", quote)
}
