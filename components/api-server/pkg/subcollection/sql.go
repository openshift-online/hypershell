package subcollection

import (
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// WhereSQL renders a validated search expression as a SQL condition with
// bound parameters. columns maps each searchable field to its SQL expression;
// values are always bound, never spliced into the SQL. A nil node renders
// "TRUE".
func WhereSQL(node *SearchNode, columns map[string]string) (string, []any, error) {
	if node == nil {
		return "TRUE", nil, nil
	}
	var b strings.Builder
	var args []any
	if err := renderNode(&b, &args, node, columns); err != nil {
		return "", nil, err
	}
	return b.String(), args, nil
}

func renderNode(b *strings.Builder, args *[]any, node *SearchNode, columns map[string]string) error {
	if node.Term != nil {
		return renderTerm(b, args, *node.Term, columns)
	}
	switch node.Op {
	case "group":
		if len(node.Children) != 1 {
			return fmt.Errorf("malformed search group")
		}
		b.WriteString("(")
		if err := renderNode(b, args, node.Children[0], columns); err != nil {
			return err
		}
		b.WriteString(")")
		return nil
	case "and", "or":
		for i, c := range node.Children {
			if i > 0 {
				b.WriteString(" " + strings.ToUpper(node.Op) + " ")
			}
			b.WriteString("(")
			if err := renderNode(b, args, c, columns); err != nil {
				return err
			}
			b.WriteString(")")
		}
		return nil
	default:
		return fmt.Errorf("unsupported search operator %q", node.Op)
	}
}

func renderTerm(b *strings.Builder, args *[]any, t SearchTerm, columns map[string]string) error {
	col, ok := columns[t.Field]
	if !ok {
		return fmt.Errorf("search field %q has no column", t.Field)
	}
	if len(t.Values) == 0 {
		return fmt.Errorf("search field %q has no value", t.Field)
	}
	switch t.Op {
	case "=":
		b.WriteString("(" + col + " = ?)")
		*args = append(*args, t.Values[0])
	case "!=":
		b.WriteString("(" + col + " <> ?)")
		*args = append(*args, t.Values[0])
	case "like":
		b.WriteString("(" + col + " LIKE ?)")
		*args = append(*args, t.Values[0])
	case "ilike":
		b.WriteString("(" + col + " ILIKE ?)")
		*args = append(*args, t.Values[0])
	case "in":
		b.WriteString("(" + col + " = ANY(?::text[]))")
		*args = append(*args, pq.Array(t.Values))
	case "not in":
		b.WriteString("(" + col + " <> ALL(?::text[]))")
		*args = append(*args, pq.Array(t.Values))
	default:
		return fmt.Errorf("unsupported search operator %q", t.Op)
	}
	return nil
}
