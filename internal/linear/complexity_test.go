package linear

import (
	"context"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// mostComplex is the complexity from which Linear refuses a query.
const mostComplex = 10_000

var firstOf = regexp.MustCompile(`\bfirst:\s*(\$?)(\w+)`)

// complexity is what Linear counts for a query (https://linear.app/developers/rate-limiting): 0.1 for each property and
// 1 for each object, and all that is in a connection as many times as the items it asks for, 50 when it does not say.
func complexity(t *testing.T, c call) int {
	t.Helper()
	q := c.Query[strings.Index(c.Query, "{"):]
	if head := c.Query[:len(c.Query)-len(q)]; strings.Contains(head, "(") {
		q = c.Query[strings.Index(c.Query, ")")+1:]
	}
	at := 0
	// until gives the text from at up to the one that closes what opens there, and goes past it.
	until := func(open, shut byte) string {
		from, deep := at, 0
		for ; at < len(q); at++ {
			switch q[at] {
			case open:
				deep++
			case shut:
				if deep--; deep == 0 {
					at++
					return q[from:at]
				}
			}
		}
		t.Fatalf("%q does not end in %q", q[from:], shut)
		return ""
	}
	blank := func() {
		for at < len(q) && strings.IndexByte(" \n\t,", q[at]) >= 0 {
			at++
		}
	}
	var fields func() (cost float64, connection bool)
	fields = func() (cost float64, connection bool) {
		for at++; ; {
			blank()
			if at == len(q) {
				t.Fatalf("the query does not end: %s", c.Query)
			}
			if q[at] == '}' {
				at++
				return cost, connection
			}
			from := at
			for at < len(q) && (q[at] == '_' || q[at] >= '0' && q[at] <= '9' || q[at]|0x20 >= 'a' && q[at]|0x20 <= 'z') {
				at++
			}
			name := q[from:at]
			if name == "" {
				t.Fatalf("no field at %q", q[at:])
			}
			blank()
			items := 50.0
			if q[at] == '(' {
				if m := firstOf.FindStringSubmatch(until('(', ')')); m != nil && m[1] == "" {
					items, _ = strconv.ParseFloat(m[2], 64)
				} else if m != nil {
					items = c.Variables[m[2]].(float64)
				}
				blank()
			}
			if q[at] != '{' {
				cost += 0.1
				continue
			}
			inside, isConnection := fields()
			if isConnection {
				cost += items * inside
			} else {
				cost += 1 + inside
			}
			connection = connection || name == "nodes"
		}
	}
	blank()
	cost, _ := fields()
	return int(math.Ceil(math.Round(cost*10) / 10))
}

// The first three are Linear's own examples, and the last two what it answered for each query.
func TestComplexityIsCountedAsLinearDoes(t *testing.T) {
	const labels = ` { nodes { id labels(first: 250) { nodes { id name } } } }
		issueLabels(first: 250, filter: {team: {null: true}}) { nodes { id name } } }`
	for query, want := range map[string]int{
		`query WhoAmI { user(id: "me") { name } }`:                                               2,
		`query { user(id: "me") { createdIssues { nodes { id title createdAt } } } }`:            66,
		`query { user(id: "me") { createdIssues(first: 10) { nodes { id title createdAt } } } }`: 14,
		`query($team: String!) { teams(filter: {key: {eq: $team}})` + labels:                     15_355,
		`query($team: String!) { teams(first: 1, filter: {key: {eq: $team}})` + labels:           602,
	} {
		if got := complexity(t, call{Query: query}); got != want {
			t.Errorf("%s\ncounts %d, not %d", query, got, want)
		}
	}
}

func TestLinearTakesEveryQuery(t *testing.T) {
	ctx, teams := context.Background(), []string{"ENG", "OPS"}
	asks := map[string]func(c Client){
		"Viewer":   func(c Client) { c.Viewer(ctx) },
		"Issue":    func(c Client) { c.Issue(ctx, "ENG-1") },
		"Comments": func(c Client) { c.Comments(ctx, "ENG-1", 100) },
		"Labeled":  func(c Client) { c.Labeled(ctx, "agent", teams) },
		"Comment":  func(c Client) { c.Comment(ctx, "ENG-1", "Done.") },
		"Move":     func(c Client) { c.Move(ctx, "ENG-1", "ENG", "Done") },
		"States":   func(c Client) { c.States(ctx, "ENG") },
		"MoveTo":   func(c Client) { c.MoveTo(ctx, "ENG-1", State{ID: "s1"}) },
		"Open":     func(c Client) { c.Open(ctx, teams, "ENG-1 pager", 100) },
		"Queue":    func(c Client) { c.Queue(ctx, teams) },
		"TeamKeys": func(c Client) { c.TeamKeys(ctx) },
		"Closings": func(c Client) { c.Closings(ctx, []string{"ENG-1"}) },
		"Titled":   func(c Client) { c.Titled(ctx, "ENG", "Fix the pager", time.Now()) },
		"Create":   func(c Client) { c.Create(ctx, "ENG", "Fix the pager", "It skips a page.", []string{"bug"}) },
	}
	of := reflect.TypeFor[Client]()
	for i := range of.NumMethod() {
		name := of.Method(i).Name
		t.Run(name, func(t *testing.T) {
			ask := asks[name]
			if ask == nil {
				t.Fatalf("add %s here, so that Linear does not refuse its queries", name)
			}
			c, calls := fakeLinear(t, map[string]string{
				"teams(":         `{"data":{"teams":{"nodes":[{"id":"team-1","key":"ENG"}]}}}`,
				"workflowStates": `{"data":{"workflowStates":{"nodes":[{"id":"s1","name":"Done"}]}}}`,
			})
			ask(c)
			if len(*calls) == 0 {
				t.Fatal("it asked nothing of Linear")
			}
			for _, asked := range *calls {
				if got := complexity(t, asked); got > mostComplex {
					t.Errorf("Linear counts %d for this query, and takes %d at most:\n%s", got, mostComplex, asked.Query)
				}
			}
		})
	}
}
