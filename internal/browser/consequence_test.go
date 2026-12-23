package browser

import "testing"

func TestWhatAsks(t *testing.T) {
	link := func(label, href string) facts { return facts{Host: "shop.example", Tag: "a", Label: label, Href: href} }
	button := func(label string) facts { return facts{Host: "shop.example", Tag: "button", Label: label} }
	form := func(label, method, action string) facts {
		return facts{Host: "shop.example", Tag: "button", Label: label, Submits: true, Form: true, Method: method, Action: action}
	}
	for name, f := range map[string]facts{
		"a link":            link("Pots", "https://shop.example/pots"),
		"a link in Spanish": link("Macetas azules", "https://shop.example/es/macetas"),
		"a tab":             button("Details"),
		"add to cart":       form("Add to cart", "post", "https://shop.example/cart/add"),
		"a search":          form("Search", "get", "https://shop.example/search"),
		"add in Japanese":   button("カートに入れる"),
		"a checkbox":        {Host: "shop.example", Tag: "input", Type: "checkbox"},
	} {
		if f.clickAsks() {
			t.Errorf("%s asks", name)
		}
	}
	for name, f := range map[string]facts{
		"buy":                    button("Buy now"),
		"order in German":        button("Zahlungspflichtig bestellen"),
		"order in Japanese":      button("注文を確定する"),
		"pay in Chinese":         button("立即支付"),
		"send in Korean":         button("메시지 보내기"),
		"delete, by its id":      {Host: "shop.example", Tag: "button", Label: "OK", Names: "deleteAccount"},
		"a button without words": button("🗑"),
		"a form that sends":      form("Continue", "post", "https://shop.example/step"),
		"a form elsewhere":       form("Search", "get", "https://other.example/search"),
		"a deleting link":        link("Here", "https://shop.example/account/delete?id=3"),
		"an email link":          link("Write to us", "mailto:hi@shop.example"),
		"a file":                 {Host: "shop.example", Tag: "input", Type: "file"},
	} {
		if !f.clickAsks() {
			t.Errorf("%s doesn't ask", name)
		}
	}
	if (facts{Host: "a.example", Form: true, Method: "get", Action: "https://a.example/find"}).enterAsks() {
		t.Error("Enter in a search asks")
	}
	if !(facts{Host: "a.example"}).enterAsks() {
		t.Error("Enter outside a form, such as in a chat box, doesn't ask")
	}
}
