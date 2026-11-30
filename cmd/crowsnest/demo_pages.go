// --demo for pages (DESIGN.md 24): the running diff job's agent has published a report with
// everything a Markdown page can show (a table, a picture, code, a diagram, a static diff and the
// job's live one), and an interactive mock-up that runs in the sandbox. They are written to the
// demo's throwaway state directory and published through the real service, as an agent's are.
// Nothing here runs outside --demo.

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jclement/crowsnest/internal/jobs"
	"github.com/jclement/crowsnest/internal/pages"
)

const demoPageReport = `# Checkout redesign: what changed and why

The checkout was three pages. It is now one, and the cart keeps its state while you pay.

## The two layouts

| Layout | Steps | Time to pay | Works at 390 px | Keeps the cart | Accessible summary | Verdict |
|---|---:|---:|:---:|:---:|:---:|---|
| One column | 1 | 41 s | yes | yes | yes | **Chosen** |
| Side by side | 1 | 38 s | no, the summary is cut off | yes | no | Rejected |
| Three pages (before) | 3 | 74 s | yes | no | yes | Replaced |

The timings are from five runs each on a throttled connection.[^runs]

- [x] The cart survives a reload
- [x] The summary is read out when it changes
- [ ] Gift cards (a job of their own)

## How it looks

![The new checkout with the summary below the form](checkout.png)

## How a payment moves

` + "```mermaid" + `
flowchart LR
  cart[Cart] --> form[Checkout form]
  form --> check{Address valid?}
  check -- no --> form
  check -- yes --> pay[Payment]
  pay --> done[Receipt]
` + "```" + `

## The handler

` + "```go" + `
// Checkout prices the cart again: the browser's total is never trusted.
func Checkout(w http.ResponseWriter, r *http.Request) {
	total, err := price(r.Context(), cartOf(r))
	if err != nil {
		http.Error(w, "the cart could not be priced", http.StatusConflict)
		return
	}
	pay(w, r, total)
}
` + "```" + `

The price used to come from the form:

` + "```diff" + `
--- a/server/checkout.go
+++ b/server/checkout.go
@@ -12,4 +12,7 @@ func Checkout(w http.ResponseWriter, r *http.Request) {
-	total := r.FormValue("total")
+	total, err := price(r.Context(), cartOf(r))
+	if err != nil {
+		return
+	}
 	pay(w, r, total)
 }
` + "```" + `

## The cart, as it is now

` + "```changes" + `
web/src/cart.ts
` + "```" + `

[^runs]: Median of five, first run of each discarded.
`

const demoPageMockup = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Checkout mock-up</title>
<style>
  body { font: 16px/1.5 system-ui, sans-serif; margin: 2rem auto; max-width: 30rem; padding: 0 1rem; }
  button { font: inherit; min-height: 44px; padding: 0 1rem; }
  output { display: block; font-size: 2rem; margin: 1rem 0; }
  img { max-width: 100%; }
</style>
<h1>Checkout mock-up</h1>
<p>Tap to add an item and watch the total.</p>
<output id="total">$0</output>
<button id="add">Add an item</button>
<p><img src="checkout.png" alt="The layout this mock-up follows"></p>
<script>
  let total = 0;
  document.getElementById("add").addEventListener("click", () => {
    total += 12;
    document.getElementById("total").textContent = "$" + total;
  });
</script>
</html>
`

// demoPageAgain is what the report gains when the demo's agent publishes it a second time.
const demoPageAgain = "\n## Since the first version\n\nThe side-by-side layout was measured again: still cut off at 390 px.\n"

// seedDemo publishes the demo's pages; again publishes the report a second time, with an addition,
// or html as a page of its own when it is given (the browser tests' hostile page).
// A reused demo database keeps the pages it has.
func (w *pageWiring) seedDemo(ctx context.Context, again bool, html string) error {
	// The job's row is there from the start; only its repository is made in the background.
	jobID, _, _ := jobs.DemoDiffReady()
	if jobID == "" {
		return nil // no git here, or a reused demo database: no diff demo to publish for
	}
	number, err := jobs.ParseID(jobID)
	if err != nil {
		return err
	}
	job, err := w.jobs.Get(ctx, jobID)
	if err != nil {
		return err
	}
	if have, err := w.List(ctx, pages.ListFilter{JobID: number}); err != nil || (len(have) > 0 && !again) {
		return err
	}
	dir := filepath.Join(w.cfg.StateDir, "demo-pages")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("making the demo's pages: %w", err)
	}
	report := demoPageReport
	if again {
		report += demoPageAgain
	}
	for name, data := range map[string][]byte{"checkout.md": []byte(report), "mockup.html": []byte(demoPageMockup), "checkout.png": demoScreenshot(), "probe.html": []byte(html)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return fmt.Errorf("making the demo's pages: %w", err)
		}
	}
	// The name a launch gives a job's agent; the demo gives it to this one only later.
	by := pages.Publisher{Owner: pages.Owner{JobID: number, ProjectID: job.ProjectID}, Agent: fmt.Sprintf("job-%d", number), Roots: []string{dir}}
	names := []string{"mockup.html", "checkout.md"}
	switch {
	case html != "":
		names = []string{"probe.html"}
	case again:
		names = names[1:]
	}
	for _, name := range names {
		if _, err := w.Publish(ctx, pages.Input{Path: filepath.Join(dir, name), Include: include(name)}, by); err != nil {
			return fmt.Errorf("publishing the demo's %s: %w", name, err)
		}
	}
	return nil
}

// include is what goes with the tests' page: it loads its picture from a script.
func include(name string) []string {
	if name == "probe.html" {
		return []string{"checkout.png"}
	}
	return nil
}
