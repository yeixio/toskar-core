package lists

import (
	"reflect"
	"testing"
)

// A request about a shared list is read in every language.
func TestParseCommand(t *testing.T) {
	keys := []string{ShoppingKey, "packing", "urlaub"}
	for _, c := range []struct {
		message string
		want    Command
	}{
		{"Add milk to the shopping list", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milk"}, Language: "en"}},
		{"add milk, eggs, and bread to our grocery list please", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milk", "Eggs", "Bread"}, Language: "en"}},
		{"Can you put some milk and eggs on the shopping list?", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milk", "Eggs"}, Language: "en"}},
		{"add mac and cheese to the shopping list", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Mac and cheese"}, Language: "en"}},
		{"add andouille sausage to the shopping list", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Andouille sausage"}, Language: "en"}},
		{"add to the shopping list: milk, eggs", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milk", "Eggs"}, Language: "en"}},
		{"add to the shopping list milk", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milk"}, Language: "en"}},
		{"Add sunscreen to the packing list", Command{Kind: CommandAdd, List: "packing", Items: []string{"Sunscreen"}, Language: "en"}},
		{"Take milk off the shopping list", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Milk"}, Language: "en"}},
		{"check off milk on the shopping list", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Milk"}, Language: "en"}},
		{"remove everything from the shopping list", Command{Kind: CommandClear, List: ShoppingKey, Language: "en"}},
		{"What’s on the shopping list?", Command{Kind: CommandShow, List: ShoppingKey, Language: "en"}},
		{"read me the shopping list", Command{Kind: CommandShow, List: ShoppingKey, Language: "en"}},
		{"Create a shared list called Packing", Command{Kind: CommandCreate, Name: "Packing", Language: "en"}},
		{"add these ingredients to the shopping list", Command{Kind: CommandUnclear, List: ShoppingKey, Language: "en"}},
		{"add the ingredients to the shopping list", Command{Kind: CommandUnclear, List: ShoppingKey, Language: "en"}},

		{"Setz Milch und Eier auf die Einkaufsliste", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milch", "Eier"}, Language: "de"}},
		{"Füge Milch zur Einkaufsliste hinzu", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Milch"}, Language: "de"}},
		{"Schreib Sonnencreme auf die Liste Urlaub", Command{Kind: CommandAdd, List: "urlaub", Items: []string{"Sonnencreme"}, Language: "de"}},
		{"Streich Milch von der Einkaufsliste", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Milch"}, Language: "de"}},
		{"Was steht auf der Einkaufsliste?", Command{Kind: CommandShow, List: ShoppingKey, Language: "de"}},
		{"Añade leche y huevos a la lista de la compra", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Leche", "Huevos"}, Language: "es"}},
		{"¿Qué hay en la lista de la compra?", Command{Kind: CommandShow, List: ShoppingKey, Language: "es"}},
		{"Quita la leche de la lista de compras", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Leche"}, Language: "es"}},
		{"Ajoute du lait et des œufs à la liste de courses", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Lait", "Œufs"}, Language: "fr"}},
		{"Qu’est-ce qu’il y a sur la liste de courses ?", Command{Kind: CommandShow, List: ShoppingKey, Language: "fr"}},
		{"Enlève le lait de la liste de courses", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Lait"}, Language: "fr"}},
		{"Aggiungi l'olio e il pane alla lista della spesa", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Olio", "Pane"}, Language: "it"}},
		{"Cosa c'è nella lista della spesa?", Command{Kind: CommandShow, List: ShoppingKey, Language: "it"}},
		{"Togli il latte dalla lista della spesa", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Latte"}, Language: "it"}},
		{"Adicione leite e ovos à lista de compras", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"Leite", "Ovos"}, Language: "pt-BR"}},
		{"O que tem na lista de compras?", Command{Kind: CommandShow, List: ShoppingKey, Language: "pt-BR"}},
		{"Tira o leite da lista de compras", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"Leite"}, Language: "pt-BR"}},
		{"買い物リストに牛乳と卵焼きを追加して", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"牛乳", "卵焼き"}, Language: "ja"}},
		{"牛乳を買い物リストに入れてください", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"牛乳"}, Language: "ja"}},
		{"買い物リストには何がある？", Command{Kind: CommandShow, List: ShoppingKey, Language: "ja"}},
		{"買い物リストから牛乳を消して", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"牛乳"}, Language: "ja"}},
		{"장보기 목록에 우유 추가해 줘", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"우유"}, Language: "ko"}},
		{"쇼핑 목록에 뭐가 있어?", Command{Kind: CommandShow, List: ShoppingKey, Language: "ko"}},
		{"쇼핑 목록에서 우유를 빼 줘", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"우유"}, Language: "ko"}},
		{"把牛奶和鸡蛋加到购物清单", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"牛奶", "鸡蛋"}, Language: "zh-Hans"}},
		{"购物清单里有什么？", Command{Kind: CommandShow, List: ShoppingKey, Language: "zh-Hans"}},
		{"把牛奶从购物清单里删掉", Command{Kind: CommandDone, List: ShoppingKey, Items: []string{"牛奶"}, Language: "zh-Hans"}},
		{"把牛奶加到購物清單", Command{Kind: CommandAdd, List: ShoppingKey, Items: []string{"牛奶"}, Language: "zh-Hant"}},
		{"購物清單裡有什麼？", Command{Kind: CommandShow, List: ShoppingKey, Language: "zh-Hant"}},
	} {
		if got := ParseCommand(c.message, keys); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.message, got, c.want)
		}
	}
}

// Everything else is an ordinary message for the model.
func TestParseCommandLeavesOrdinaryMessages(t *testing.T) {
	for _, m := range []string{
		"",
		"Make me a shopping list for lasagna",
		"Write a shopping list for a barbecue",
		"Add milk to the list",
		"Add a column to the table",
		"How do I add milk to the shopping list?",
		"What's on the shopping list for a week of vegan dinners?",
		"Add milk to the shopping list and tell me how to make yogurt",
		"Add sunscreen to the beach list",
		"Create a list called Packing",
		"What's on TV tonight?",
		"add packing to the calendar",
		"Schreib mir eine Einkaufsliste für Lasagne",
		"购物清单怎么写？",
	} {
		if got := ParseCommand(m, []string{ShoppingKey, "packing"}); got.Kind != CommandNone {
			t.Errorf("%q was read as %+v", m, got)
		}
	}
}

func TestKey(t *testing.T) {
	for name, want := range map[string]string{
		"Packing": "packing", "Packing list": "packing", "Liste Urlaub": "urlaub", "Shopping list": ShoppingKey,
		"Einkaufsliste": ShoppingKey, "买菜清单": ShoppingKey, "旅行清单": "旅行", "List": "list", "Hardware  Store": "hardware store",
	} {
		if got := Key(name); got != want {
			t.Errorf("Key(%q) = %q, want %q", name, got, want)
		}
	}
}

// Korean may put a space between a list's name and the word for a list.
func TestParseCommandSpacedKoreanName(t *testing.T) {
	want := Command{Kind: CommandAdd, List: "여행", Items: []string{"텐트"}, Language: "ko"}
	for _, m := range []string{"여행 목록에 텐트 추가해 줘", "여행목록에 텐트 추가해 줘"} {
		if got := ParseCommand(m, []string{ShoppingKey, "여행"}); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v", m, got)
		}
	}
}
