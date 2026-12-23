package browser

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/chromedp/chromedp"
)

// A person can let Toskar click and type on one site for a chat (#1370).
// What buys, sends, posts, or deletes still asks each time, and so does
// anything that can't be told apart from it.

// facts are what a step on the page would act on.
type facts struct {
	Host  string `json:"host"`
	Label string `json:"label"`
	Tag   string `json:"tag"`
	Type  string `json:"type"`
	Href  string `json:"href"`
	// Names are its id, name, and value, which may say more than its label.
	Names string `json:"names"`
	// Submits is a button that sends its form, by Method to Action.
	Submits bool   `json:"submits"`
	Form    bool   `json:"form"`
	Method  string `json:"method"`
	Action  string `json:"action"`
	Search  bool   `json:"search"`
}

const factsJS = `(() => {
  const e = document.querySelector('[data-ygg-ref="%d"]'); if (!e) return null;
  const tag = e.tagName.toLowerCase(), type = (e.getAttribute('type') || '').toLowerCase();
  const img = e.querySelector('img[alt]');
  const label = [e.getAttribute('aria-label'), e.innerText, tag === 'input' && /^(submit|button|reset|image)$/.test(type) ? e.value : '', e.title, e.alt, img && img.alt].filter(Boolean).join(' ').replace(/\s+/g, ' ').trim();
  const f = e.form || e.closest('form');
  const from = f && (e.getAttribute('formaction') ? e.formAction : f.getAttribute('action') ? new URL(f.getAttribute('action'), location.href).href : location.href);
  const link = e.closest('a[href]');
  return { host: location.hostname, label: (label || e.placeholder || e.name || '').slice(0, 300), tag, type, href: link ? link.href : '',
    names: [e.id, e.getAttribute('name'), e.getAttribute('data-action')].filter(Boolean).join(' '),
    submits: !!f && ((tag === 'button' && (type === '' || type === 'submit')) || (tag === 'input' && (type === 'submit' || type === 'image'))),
    form: !!f, method: f ? (e.getAttribute('formmethod') || f.getAttribute('method') || 'get').toLowerCase() : '', action: from || '',
    search: type === 'search' || !!e.closest('[role=search]') || e.getAttribute('role') === 'searchbox' };
})()`

// OnPage is where a step would act: the open page's site, and what it's
// called there. asks is set when it may do something the person should see
// first, such as buy or send.
type OnPage struct {
	Site   string
	Target string
	Asks   bool
}

// Look says what clicking or typing at ref would do, without doing it. Site
// is "" when nothing is open or the ref is gone.
func (m *Manager) Look(_ context.Context, key string, ref int, typing, submit bool) OnPage {
	s, ok := m.open(key)
	if !ok {
		return OnPage{}
	}
	var f *facts
	if err := s.do(5*time.Second, chromedp.Evaluate(fmt.Sprintf(factsJS, ref), &f)); err != nil || f == nil {
		return OnPage{}
	}
	label := f.Label
	if r := []rune(label); len(r) > 80 {
		label = string(r[:80]) + "…"
	}
	asks := f.clickAsks()
	if typing {
		asks = submit && f.enterAsks()
	}
	return OnPage{Site: strings.ToLower(f.Host), Target: label, Asks: asks}
}

func (f facts) clickAsks() bool {
	if consequential(f.Label) || consequential(f.Names) || f.Type == "file" {
		return true
	}
	if f.Href != "" {
		return linkAsks(f.Href)
	}
	if f.Submits {
		return f.formAsks() && !addsToCart(f.Label)
	}
	// A button without a word on it could be anything.
	return (f.Tag == "button" || f.Type == "button" || f.Type == "image") && !hasLetters(f.Label)
}

// enterAsks is pressing Enter in a field: it sends a form, or in a page
// without one, perhaps a message.
func (f facts) enterAsks() bool {
	if !f.Form {
		return !f.Search
	}
	return f.formAsks()
}

func (f facts) formAsks() bool {
	u, err := url.Parse(f.Action)
	if err != nil || !strings.EqualFold(u.Hostname(), f.Host) || linkAsks(f.Action) {
		return true
	}
	return f.Method != "get" && !f.Search
}

// linkAsks reports an address that does something by being opened.
func linkAsks(href string) bool {
	u, err := url.Parse(href)
	if err != nil {
		return true
	}
	switch u.Scheme {
	case "http", "https":
		return consequentialPath(u.Path + " " + u.RawQuery)
	case "javascript":
		return false // its label is all there is to go by
	}
	return true // mailto:, tel:, and apps
}

func hasLetters(s string) bool { return strings.IndexFunc(s, unicode.IsLetter) >= 0 }

// wordsOf are a text's words in lower case; "placeOrder" is two.
func wordsOf(s string) []string {
	var b strings.Builder
	lower := false
	for _, r := range s {
		if unicode.IsUpper(r) && lower {
			b.WriteByte(' ')
		}
		lower = unicode.IsLower(r)
		if unicode.IsLetter(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

func consequential(s string) bool {
	for _, w := range wordsOf(s) {
		if _, ok := doingWords[w]; ok {
			return true
		}
	}
	for _, w := range doingParts {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func consequentialPath(s string) bool {
	if plain, err := url.QueryUnescape(s); err == nil {
		s = plain
	}
	for _, w := range wordsOf(s) {
		if _, ok := pathWords[w]; ok {
			return true
		}
	}
	return false
}

// addsToCart is a form that only fills a cart: buying it asks later.
func addsToCart(label string) bool {
	l := " " + strings.Join(wordsOf(label), " ") + " "
	for _, p := range cartPhrases {
		if strings.Contains(l, p) {
			return true
		}
	}
	return false
}

func set(words string) map[string]struct{} {
	out := map[string]struct{}{}
	for _, w := range strings.Fields(words) {
		out[w] = struct{}{}
	}
	return out
}

// doingWords are words, in the languages Toskar speaks, on a button that
// buys, sends, posts, agrees, or deletes. Too many is an extra question; too
// few is something done unasked.
var doingWords = set(`
buy purchase order checkout pay payment subscribe unsubscribe donate bid rent reserve booking
send post publish submit share reply comment tweet message email invite upload vote
delete remove erase clear cancel deactivate discard reset revoke disconnect
transfer withdraw deposit confirm accept agree authorize authorise allow grant approve
sign signup register enroll enrol join apply save update install place logout
kaufen kauf bestellen bestellung kasse bezahlen zahlen zahlungspflichtig abonnieren abbestellen spenden bieten mieten buchen reservieren
senden absenden abschicken verschicken veröffentlichen posten teilen antworten kommentieren einladen hochladen abstimmen
löschen entfernen stornieren abbrechen kündigen zurücksetzen verwerfen
überweisen bestätigen akzeptieren zustimmen erlauben genehmigen registrieren bewerben speichern abmelden
comprar compra pedido pedir pagar pago suscribir suscribirse suscribirme donar pujar alquilar reservar
enviar publicar compartir responder comentar invitar subir votar
eliminar borrar quitar cancelar anular descartar restablecer
transferir retirar confirmar aceptar acepto autorizar permitir aprobar registrarse registrarme inscribirse solicitar guardar
acheter achat commander commande payer paiement abonner désabonner donner enchérir louer réserver
envoyer publier partager répondre commenter inviter téléverser voter
supprimer effacer retirer annuler résilier réinitialiser
transférer virer confirmer accepter accepte autoriser permettre approuver inscrire postuler enregistrer valider
acquista acquistare compra comprare ordina ordinare ordine paga pagare pagamento cassa abbonati iscriviti dona offri noleggia prenota prenotare
invia inviare pubblica pubblicare condividi rispondi commenta invita carica vota
elimina eliminare cancella cancellare rimuovi annulla disdici reimposta
trasferisci preleva conferma confermare accetta accetto autorizza consenti approva registrati candidati salva
encomendar finalizar assinar doar alugar compartilhar convidar carregar votar
excluir apagar remover aceitar aceito inscrever cadastrar salvar
`)

// doingParts are the same in languages written without spaces between words,
// or with endings on them.
var doingParts = strings.Fields(`
購入 注文 買う 支払 決済 レジ 申し込 申込 登録 送信 送る 投稿 公開 共有 返信 招待 削除 消去 取消 取り消 キャンセル 解約 予約 確認 確定 承認 許可 同意 保存 応募 寄付
구매 주문 결제 구독 기부 보내기 전송 게시 공유 답글 댓글 초대 업로드 삭제 제거 취소 해지 예약 확인 확정 승인 허용 동의 저장 제출 가입 신청 송금
购买 購買 下单 下單 结账 結帳 結賬 结算 結算 付款 支付 订阅 訂閱 捐 发送 發送 传送 傳送 发布 發布 發佈 发表 發表 提交 分享 回复 回覆 评论 評論 留言 邀请 邀請 上传 上傳
删除 刪除 移除 清空 取消 退订 退訂 预订 預訂 预约 預約 确认 確認 确定 確定 同意 接受 授权 授權 允许 允許 保存 儲存 注册 註冊 申请 申請 转账 轉帳 轉賬
`)

// pathWords are those that, in an address, mean opening it does something.
var pathWords = set(`
buy purchase checkout pay payment subscribe unsubscribe donate send publish submit
delete remove erase cancel deactivate revoke transfer withdraw confirm approve accept logout signout
`)

var cartPhrases = []string{
	" add to cart ", " add to basket ", " add to bag ", " in den warenkorb ", " añadir al carrito ", " agregar al carrito ", " añadir a la cesta ",
	" ajouter au panier ", " aggiungi al carrello ", " adicionar ao carrinho ", " カートに入れる ", " カートに追加 ", " 장바구니 담기 ", " 장바구니에 담기 ",
	" 加入购物车 ", " 加入購物車 ",
}
