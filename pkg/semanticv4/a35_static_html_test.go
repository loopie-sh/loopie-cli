package semanticv4

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanProjectStaticHTMLAndServerTemplates(t *testing.T) {
	dir := t.TempDir()
	htmlContent := `<!doctype html>
<html>
<head><title>Static Store</title></head>
<body>
  <nav><a href="/cart.html">View Cart</a></nav>
  <main>
    <button id="buy-btn" type="button">Buy Now</button>
    <form action="/checkout" method="post">
      <input type="email" name="email" placeholder="Email" />
      <button type="submit">Checkout</button>
    </form>
  </main>
</body>
</html>`
	ejsContent := `<section>
  <button type="button" id="apply-coupon">Apply Coupon</button>
  <a href="/account">My Account</a>
</section>`

	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(htmlContent), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "views"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "views", "promo.ejs"), []byte(ejsContent), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := ScanProject(dir, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanProject failed: %v", err)
	}
	if len(res.Controls) < 3 {
		t.Fatalf("expected >= 3 interactive controls from static HTML + EJS template, got %d", len(res.Controls))
	}
}
