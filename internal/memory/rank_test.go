package memory

import (
	"fmt"
	"strings"
	"testing"
)

type shelfNote struct {
	name, kind, description string
	tags, sources, applies  []string
}

func (n shelfNote) put(t *testing.T, b Brain, shelf, body string) {
	t.Helper()
	var meta strings.Builder
	for key, list := range map[string][]string{"tags": n.tags, "sources": n.sources, "applies_to": n.applies} {
		if len(list) > 0 {
			meta.WriteString(key + ":\n")
			for _, v := range list {
				meta.WriteString("  - " + v + "\n")
			}
		}
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\nkind: %s\nscope: project:%s\n%s---\n\n%s\n",
		n.name, n.description, n.kind, shelf, meta.String(), body)
	if _, err := b.Store.PutBrain("projects/"+shelf+"/"+n.name+".md", []byte(content), "", "pc", "push"); err != nil {
		t.Fatal(err)
	}
}

func forTask(b Brain, text string) string { return b.ForWork([]string{"shop"}, "shop", text) }

// crowd fills the shelf shop with n long pitfalls about the repository that have nothing to do with the tasks below.
func crowd(t *testing.T, b Brain, n int) {
	t.Helper()
	topics := []string{"logging", "metrics", "queues", "emails", "search", "exports", "caching", "uploads"}
	for i := range n {
		topic := topics[i%len(topics)]
		shelfNote{name: fmt.Sprintf("%s-%02d", topic, i), kind: "pitfall", description: "Something about " + topic,
			tags: []string{topic}, sources: []string{fmt.Sprintf("file:shop/services/%s/handler%d.go", topic, i)}}.
			put(t, b, "shop", strings.Repeat(topic+" detail. ", 80))
	}
}

func firstNote(block string) string {
	_, rest, _ := strings.Cut(block, "The project's notes:\n\n### ")
	name, _, _ := strings.Cut(rest, " ")
	return name
}

func TestEachTaskGetsTheNotesOfItsFilesAndTopicFirst(t *testing.T) {
	b := brain(t)
	crowd(t, b, 30)
	shelfNote{name: "coupon-rounding", kind: "decision", description: "Discounts round down to the cent",
		tags: []string{"checkout"}, sources: []string{"file:shop/checkout/discount.go"}}.put(t, b, "shop", "Round down.")
	shelfNote{name: "session-cookie", kind: "preference", description: "Sessions live in a signed cookie, never in the URL",
		tags: []string{"auth"}}.put(t, b, "shop", "Sign it.")

	checkout := forTask(b, "fix: a coupon of 10% takes one cent too many in checkout/discount.go")
	login := forTask(b, "feat(auth): keep the session after the password changes")
	if got := firstNote(checkout); got != "coupon-rounding" {
		t.Errorf("the checkout task begins with %q:\n%s", got, checkout)
	}
	if got := firstNote(login); got != "session-cookie" {
		t.Errorf("the login task begins with %q:\n%s", got, login)
	}
	if len(checkout) > workBudget+200 || len(login) > workBudget+200 {
		t.Errorf("the blocks took %d and %d bytes", len(checkout), len(login))
	}
}

func TestANoteThatAppliesToANamedFileGoesWhole(t *testing.T) {
	b := brain(t)
	crowd(t, b, 60)
	shelfNote{name: "invoice-numbers", kind: "decision", description: "Invoice numbers never skip one",
		applies: []string{"billing/invoices/**"}}.put(t, b, "shop", "Take the number inside the transaction that saves the invoice.")

	got := forTask(b, "The PDF of an invoice shows the wrong date: see `billing/invoices/pdf.go`.")
	if !strings.Contains(got, "### invoice-numbers (decision)") || !strings.Contains(got, "inside the transaction") {
		t.Errorf("the note for billing/invoices/** did not go whole:\n%s", got)
	}
	if strings.Contains(got, "### logging-00") {
		t.Errorf("a note with nothing to do with the task went whole while one that has did:\n%s", got)
	}
}

func TestWithNothingInCommonTheOrderIsAsToday(t *testing.T) {
	b := brain(t)
	crowd(t, b, 30)
	shelfNote{name: "coupon-rounding", kind: "decision", description: "Discounts round down to the cent",
		tags: []string{"checkout"}, sources: []string{"file:shop/checkout/discount.go"}}.put(t, b, "shop", "Round down.")

	today := forTask(b, "")
	if got := forTask(b, "Translate the footer of the landing page into Portuguese."); got != today {
		t.Errorf("a task with nothing in common changed the block:\n%s\nwhat it was:\n%s", got, today)
	}
	if got := firstNote(today); !strings.Contains(today, "### "+got) || strings.Contains(got, "coupon") {
		t.Errorf("the block begins with %q, not with a pitfall about the repository:\n%s", got, today)
	}
	ranked := b.Rank("Translate the footer of the landing page into Portuguese.", []string{"shop"}, "shop")
	if len(ranked) != 31 || ranked[0].Note.Name != firstNote(today) || ranked[30].Note.Name != "coupon-rounding" || ranked[0].Relevant() {
		t.Errorf("ranked %d notes, first %s", len(ranked), ranked[0].Note.Name)
	}
}

func TestRankScoresFilesAndWords(t *testing.T) {
	b := brain(t)
	crowd(t, b, 16)
	shelfNote{name: "retry-budget", kind: "pitfall", description: "Retries share one budget",
		applies: []string{"services/payments/**"}}.put(t, b, "shop", "One budget.")
	shelfNote{name: "worker-binary", kind: "pitfall", description: "The worker reads its version from the binary",
		applies: []string{"cmd/shop/worker*.go"}}.put(t, b, "shop", "Version.")
	shelfNote{name: "bundle-size", kind: "pitfall", description: "The bundle has a ceiling",
		applies: []string{"web/**"}}.put(t, b, "shop", "Split it.")
	shelfNote{name: "vendored-fonts", kind: "decision", description: "Fonts are vendored",
		sources: []string{"file:shop/assets/fonts/inter.woff2"}}.put(t, b, "shop", "No CDN.")
	for _, c := range []struct{ text, want string }{
		{"Look at services/payments/ before you touch anything", "retry-budget"},
		{"worker_update.go restarts twice", "worker-binary"},
		{"cmd/shop/serve.go should log less", "worker-binary"},
		{"Bump the retries of the payment client", "retry-budget"},
		{"Everything under web/ goes through the new router", "bundle-size"},
		{"Clean up assets/ before the release", "vendored-fonts"},
	} {
		if got := b.Rank(c.text, []string{"shop"}, "shop"); got[0].Note.Name != c.want || !got[0].Relevant() {
			t.Errorf("for %q the first is %s (%.1f)", c.text, got[0].Note.Name, got[0].Score)
		}
	}
	if got := mentioned("See https://example.com/a/b.go, `internal/x/y.go:12`, kamar.yaml and docs/."); fmt.Sprint(got) !=
		"[{internal/x/y.go false} {kamar.yaml false} {docs true}]" {
		t.Errorf("mentioned %v", got)
	}
}
