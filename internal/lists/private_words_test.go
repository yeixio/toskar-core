package lists

import (
	"reflect"
	"testing"
)

// The titles there are, whose words the requests below name.
var privateTitles = []string{"Packing", "Garage door", "Urlaub", "viaje", "voyage", "viaggio", "viagem", "旅行", "여행", "旅游", "旅遊"}

func TestParsePrivate(t *testing.T) {
	cases := map[string]Command{
		// English
		"Private note: The garage code is 4417, for me.":           {Kind: CommandNote, Name: "The garage code is 4417, for me."},
		"Make a private note that the gate sticks":                 {Kind: CommandNote, Name: "the gate sticks"},
		"Make a private grocery list: eggs, milk and coffee":       {Kind: CommandCreate, Name: "Grocery", Items: []string{"Eggs", "Milk", "Coffee"}},
		"Create a private list called Cabin trip":                  {Kind: CommandCreate, Name: "Cabin trip"},
		"make a private checklist: tent, stove":                    {Kind: CommandCreate, Items: []string{"Tent", "Stove"}},
		"Add bread to my private grocery list":                     {Kind: CommandAdd, List: ShoppingKey, Items: []string{"Bread"}},
		"please add a tent and a stove to my private packing list": {Kind: CommandAdd, List: "Packing", Items: []string{"A tent", "A stove"}},
		"Check off tent on my private packing list":                {Kind: CommandDone, List: "Packing", Items: []string{"Tent"}},
		"What's on my private packing list?":                       {Kind: CommandShow, List: "Packing"},
		"Show me my private garage door note":                      {Kind: CommandShow, List: "Garage door"},
		"show my private notes":                                    {Kind: CommandAll},
		"Delete my private packing list":                           {Kind: CommandDelete, List: "Packing"},
		"add it to my private packing list":                        {Kind: CommandUnclear, List: "Packing", Items: nil},
		"What's on my private birthday list?":                      {Kind: CommandMissing},
		// The other languages
		"Private Notiz: Der Code ist 4417.":                   {Kind: CommandNote, Name: "Der Code ist 4417."},
		"Setz Zelt auf meine private Urlaub Liste":            {Kind: CommandAdd, List: "Urlaub", Items: []string{"Zelt"}},
		"Zeig mir meine privaten Notizen":                     {Kind: CommandAll},
		"Nota privada: el código es 4417":                     {Kind: CommandNote, Name: "el código es 4417"},
		"Añade carpa a mi lista privada de viaje":             {Kind: CommandAdd, List: "viaje", Items: []string{"Carpa"}},
		"Note privée : le code est 4417":                      {Kind: CommandNote, Name: "le code est 4417"},
		"Montre-moi ma liste privée de voyage":                {Kind: CommandShow, List: "voyage"},
		"Crea una lista privata per Vacanze: tenda, fornello": {Kind: CommandCreate, Name: "Vacanze", Items: []string{"Tenda", "Fornello"}},
		"Elimina la mia lista privata di viaggio":             {Kind: CommandDelete, List: "viaggio"},
		"Adicione barraca à minha lista privada de viagem":    {Kind: CommandAdd, List: "viagem", Items: []string{"Barraca"}},
		"Mostre minhas notas particulares":                    {Kind: CommandAll},
		"プライベートメモ：番号は4417":                                    {Kind: CommandNote, Name: "番号は4417"},
		"プライベートな旅行リストにテントを追加して":                               {Kind: CommandAdd, List: "旅行", Items: []string{"テント"}},
		"비공개 메모: 번호는 4417":                                    {Kind: CommandNote, Name: "번호는 4417"},
		"내 비공개 여행 목록에 텐트를 추가해 줘":                              {Kind: CommandAdd, List: "여행", Items: []string{"텐트"}},
		"私密笔记：密码是4417":                                        {Kind: CommandNote, Name: "密码是4417"},
		"把帐篷加到我的私密旅游清单":                                       {Kind: CommandAdd, List: "旅游", Items: []string{"帐篷"}},
		"顯示我的私密筆記":                                            {Kind: CommandAll},
		"刪除我的私密旅遊清單":                                          {Kind: CommandDelete, List: "旅遊"},
		// Typos, which leave entries and notes as they were written.
		"Prviate note: the grage code is 4417":                   {Kind: CommandNote, Name: "the grage code is 4417"},
		"privat noet: call the vet":                              {Kind: CommandNote, Name: "call the vet"},
		"Private note: the pirate costume is at Sam's":           {Kind: CommandNote, Name: "the pirate costume is at Sam's"},
		"Add lost keys to my pivate packing lsit":                {Kind: CommandAdd, List: "Packing", Items: []string{"Lost keys"}},
		"Shwo my privte notes":                                   {Kind: CommandAll},
		"Creat a private list called Trip: tent":                 {Kind: CommandCreate, Name: "Trip", Items: []string{"Tent"}},
		"Note privee : le code est 4417":                         {Kind: CommandNote, Name: "le code est 4417"},
		"Setz Zelt auf meine prviate Urlaub Liste":               {Kind: CommandAdd, List: "Urlaub", Items: []string{"Zelt"}},
		"Show my pirate notes":                                   {},
		"What is the best primate list?":                         {},
		"Note: the pirate party is on Friday":                    {},
		"Montre la liste prise hier":                             {},
		"Why is my privacy screen peeling?":                      {},
		"Add milk to the grocery list, and tell me about privet": {},
		// Not about private notes
		"Show me the private property laws":                {},
		"What are the best private note taking apps?":      {},
		"Is this chat private?":                            {},
		"Add milk to the packing list":                     {},
		"Show me a list of private schools near Anchorage": {},
		"Write a private letter to my landlord":            {},
		"Montre la liste des écoles privées":               {},
		"Zeig mir private Krankenkassen":                   {},
		"私密":                                               {},
	}
	for message, want := range cases {
		got := ParsePrivate(message, privateTitles)
		got.Language = ""
		if want.Kind != "" && !MentionsPrivate(message) {
			t.Errorf("MentionsPrivate(%q) = false", message)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("ParsePrivate(%q) = %+v, want %+v", message, got, want)
		}
	}
}

func TestParsePrivateLocked(t *testing.T) {
	// A locked person's titles aren't known, and it's still their request.
	if got := ParsePrivate("Add milk to my private packing list", nil); got.Kind != CommandMissing {
		t.Errorf("without titles: %+v", got)
	}
}

func TestShoppingTitle(t *testing.T) {
	for title, want := range map[string]bool{"Grocery": true, "Shopping list": true, "Einkaufsliste": true, "Packing": false, "": false} {
		if got := ShoppingTitle(title); got != want {
			t.Errorf("ShoppingTitle(%q) = %v, want %v", title, got, want)
		}
	}
}
