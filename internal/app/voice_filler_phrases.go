package app

// The phrases voice mode says while an answer waits on a tool (#1493), by
// kind of tool and voice language. Each is a whole sentence, so it's read
// aloud at once, and short, so it's over before the answer is ready. A
// person can add their own or replace these in Settings › Voice.
//
// The kinds: web for the internet, places, maps and the news; files for
// the person's files and documents; data for sheets, connected services
// and what Toskar remembers; calendar; home for Home Assistant, cameras
// and automations; messages for email; code for git and code; media for
// making pictures, video and sound; other for any other tool; and still,
// said when a tool is still running a while later.
var fillerKinds = []string{"web", "files", "data", "calendar", "home", "messages", "code", "media", "other", "still"}

var voiceFillers = map[string]map[string][]string{
	"en": {
		"web": {
			"I don't know offhand, let me look that up.", "Hmm, let me look that up.", "Not sure, let me check on that.",
			"One sec, I'll look that up.", "Let me search for that.", "Good question, let me check online.",
			"Let me see what I can find.", "I'll look that up for you.", "Let me check the latest on that.",
			"Hang on, I'm searching.", "Let me find out.", "Give me a moment to look around.",
			"I'll do a quick search.", "Let me pull that up.", "Checking the web now.", "Let me see what's out there.",
		},
		"files": {
			"Let me open that up.", "I'll take a look at the file.", "One sec, I'm reading it.",
			"Let me go through that.", "Let me find it in your files.", "I'll dig through your files.",
			"Let me check the document.", "Give me a moment to read it.", "Opening it now.",
			"Let me see what it says.", "I'll skim through it.", "Let me look in your folders.",
			"Let me find the right file.", "Reading it now.",
		},
		"data": {
			"Hmm, let me check.", "Let me have a look.", "One sec, I'll check.",
			"Let me run the numbers.", "I'll pull up the data.", "Let me look at the figures.",
			"Let me check what's there.", "Crunching that now.", "Let me add that up.",
			"I'll look through the records.", "Let me see what I have on that.", "Checking now.",
			"Let me check my notes.", "Let me see what I remember.",
		},
		"calendar": {
			"Let me check your calendar.", "One sec, looking at your schedule.", "Let me see when you're free.",
			"I'll check your week.", "Let me look at your day.", "Checking your calendar now.",
			"Let me find a time.", "Let me see what's coming up.", "I'll pull up your schedule.",
			"Let me look at the dates.", "One moment, checking your plans.", "Let me see what you have on.",
		},
		"home": {
			"Let me check the house.", "One sec, I'll take a look.", "Let me see what the camera sees.",
			"Checking on that now.", "Let me get on that.", "I'll take care of it.",
			"Let me look at the devices.", "One moment, talking to the house.", "Let me see how things are at home.",
			"Sure, give me a second.", "On it.", "Let me check the sensors.",
		},
		"messages": {
			"Let me check your email.", "One sec, looking through your inbox.", "Let me find that message.",
			"I'll look through your mail.", "Let me see who wrote.", "Checking your messages now.",
			"Let me pull up that email.", "Let me write that up.", "I'll draft that now.", "Let me read it over.",
		},
		"code": {
			"Let me look at the code.", "One sec, I'm checking the repo.", "Let me see what changed.",
			"I'll dig into the code.", "Let me run that.", "Let me check the history.",
			"Give me a moment with the code.", "Let me trace that through.", "Looking at the project now.",
			"Let me try it out.",
		},
		"media": {
			"Let me make that.", "Working on it now.", "This takes a moment, I'm making it.",
			"Let me get creative.", "I'm putting it together.", "One sec, it's coming together.",
			"Let me sketch that out.", "Give me a moment to make it.",
		},
		"other": {
			"Hmm, one moment.", "Let me work on that.", "Give me a second.",
			"Okay, let me do that.", "Sure, one sec.", "Let me take care of that.",
			"Working on it.", "Let me sort that out.", "Alright, on it.", "Bear with me a moment.",
			"Let me figure that out.", "Let me get that for you.",
		},
		"still": {
			"Still looking.", "Still on it.", "Almost there.", "Just a bit longer.",
			"This one's taking a moment.", "Hang tight, nearly done.", "Still working on it.",
			"Getting there.", "Bear with me.", "Nearly have it.", "Still checking.", "A little longer.",
		},
	},
	"de": {
		"web":      {"Das weiß ich nicht genau, ich schau mal nach.", "Hm, ich schau mal nach.", "Moment, ich suche das kurz.", "Ich suche das schnell im Netz.", "Mal sehen, was ich finde.", "Ich schau mal, was es Neues gibt."},
		"files":    {"Ich öffne das mal.", "Moment, ich lese es.", "Ich schau in deine Dateien.", "Ich geh das kurz durch.", "Mal sehen, was drinsteht.", "Ich suche die richtige Datei."},
		"data":     {"Hm, ich schau mal.", "Moment, ich sehe nach.", "Ich rechne das kurz durch.", "Ich hole die Daten.", "Mal sehen, was ich habe.", "Ich prüfe das."},
		"calendar": {"Ich schau in deinen Kalender.", "Moment, ich prüfe deine Termine.", "Mal sehen, wann du Zeit hast.", "Ich schau mir deine Woche an.", "Ich suche einen Termin.", "Mal sehen, was ansteht."},
		"home":     {"Ich schau mal nach dem Haus.", "Moment, ich kümmere mich drum.", "Mal sehen, was die Kamera zeigt.", "Ich prüfe die Geräte.", "Wird erledigt.", "Einen Moment, ich frag das Haus."},
		"messages": {"Ich schau in deine E-Mails.", "Moment, ich suche die Nachricht.", "Ich geh deinen Posteingang durch.", "Ich schreibe das kurz.", "Mal sehen, wer geschrieben hat.", "Ich lese es durch."},
		"code":     {"Ich schau mir den Code an.", "Moment, ich prüfe das Repo.", "Mal sehen, was sich geändert hat.", "Ich probier das aus.", "Ich geh den Code durch.", "Ich schau in die Historie."},
		"media":    {"Ich mache das gleich.", "Ich arbeite dran.", "Das dauert einen Moment, ich erstelle es.", "Ich setze es zusammen.", "Gleich fertig.", "Moment, das entsteht gerade."},
		"other":    {"Hm, einen Moment.", "Moment bitte.", "Ich kümmere mich drum.", "Klar, eine Sekunde.", "Ich bin dran.", "Lass mich das erledigen."},
		"still":    {"Ich bin noch dran.", "Gleich hab ich's.", "Noch einen Moment.", "Dauert etwas länger.", "Fast fertig.", "Ich suche noch."},
	},
	"es": {
		"web":      {"No lo sé de memoria, déjame buscarlo.", "Mmm, déjame buscarlo.", "Un momento, lo busco.", "Voy a buscarlo en internet.", "A ver qué encuentro.", "Déjame ver lo último sobre eso."},
		"files":    {"Déjame abrirlo.", "Un momento, lo estoy leyendo.", "Voy a buscar en tus archivos.", "Déjame revisarlo.", "A ver qué dice.", "Busco el archivo correcto."},
		"data":     {"Mmm, déjame ver.", "Un momento, lo reviso.", "Hago las cuentas.", "Saco los datos.", "A ver qué tengo.", "Lo compruebo."},
		"calendar": {"Miro tu calendario.", "Un momento, reviso tu agenda.", "A ver cuándo estás libre.", "Reviso tu semana.", "Busco un hueco.", "A ver qué tienes pendiente."},
		"home":     {"Echo un vistazo a la casa.", "Un momento, me encargo.", "A ver qué ve la cámara.", "Reviso los dispositivos.", "Ahora mismo.", "Un momento, hablo con la casa."},
		"messages": {"Miro tu correo.", "Un momento, busco el mensaje.", "Reviso tu bandeja de entrada.", "Lo redacto ahora.", "A ver quién escribió.", "Lo leo."},
		"code":     {"Miro el código.", "Un momento, reviso el repositorio.", "A ver qué cambió.", "Lo pruebo.", "Repaso el código.", "Miro el historial."},
		"media":    {"Lo hago ahora.", "Estoy en ello.", "Esto tarda un poco, lo estoy creando.", "Lo estoy montando.", "Ya casi.", "Un momento, está tomando forma."},
		"other":    {"Mmm, un momento.", "Dame un segundo.", "Me encargo.", "Claro, un segundo.", "Estoy en ello.", "Déjame resolverlo."},
		"still":    {"Sigo en ello.", "Ya casi lo tengo.", "Un momento más.", "Está tardando un poco.", "Casi listo.", "Sigo buscando."},
	},
	"fr": {
		"web":      {"Je ne sais pas de tête, je regarde.", "Hum, je regarde ça.", "Un instant, je cherche.", "Je fais une recherche rapide.", "Voyons ce que je trouve.", "Je regarde les dernières nouvelles."},
		"files":    {"Je l'ouvre.", "Un instant, je le lis.", "Je cherche dans tes fichiers.", "Je le parcours.", "Voyons ce qu'il dit.", "Je cherche le bon fichier."},
		"data":     {"Hum, je vérifie.", "Un instant, je regarde.", "Je fais le calcul.", "Je sors les données.", "Voyons ce que j'ai.", "Je contrôle ça."},
		"calendar": {"Je regarde ton agenda.", "Un instant, je vérifie ton planning.", "Voyons quand tu es libre.", "Je regarde ta semaine.", "Je cherche un créneau.", "Voyons ce qui arrive."},
		"home":     {"Je jette un œil à la maison.", "Un instant, je m'en occupe.", "Voyons ce que voit la caméra.", "Je vérifie les appareils.", "C'est parti.", "Un instant, je parle à la maison."},
		"messages": {"Je regarde tes e-mails.", "Un instant, je cherche le message.", "Je parcours ta boîte de réception.", "Je le rédige.", "Voyons qui a écrit.", "Je le relis."},
		"code":     {"Je regarde le code.", "Un instant, je vérifie le dépôt.", "Voyons ce qui a changé.", "Je l'essaie.", "Je parcours le code.", "Je regarde l'historique."},
		"media":    {"Je le fais tout de suite.", "J'y travaille.", "Ça prend un moment, je le crée.", "Je l'assemble.", "Presque fini.", "Un instant, ça prend forme."},
		"other":    {"Hum, un instant.", "Une seconde.", "Je m'en occupe.", "Bien sûr, une seconde.", "J'y suis.", "Laisse-moi régler ça."},
		"still":    {"Je suis toujours dessus.", "J'y suis presque.", "Encore un instant.", "Ça prend un peu de temps.", "Presque fini.", "Je cherche encore."},
	},
	"it": {
		"web":      {"Non lo so a memoria, lo cerco.", "Mmm, lo cerco subito.", "Un attimo, controllo.", "Faccio una ricerca veloce.", "Vediamo cosa trovo.", "Guardo le ultime notizie."},
		"files":    {"Lo apro.", "Un attimo, lo sto leggendo.", "Cerco nei tuoi file.", "Lo scorro.", "Vediamo cosa dice.", "Cerco il file giusto."},
		"data":     {"Mmm, fammi vedere.", "Un attimo, verifico.", "Faccio i conti.", "Prendo i dati.", "Vediamo cosa ho.", "Lo controllo."},
		"calendar": {"Guardo il tuo calendario.", "Un attimo, controllo gli impegni.", "Vediamo quando sei libero.", "Guardo la tua settimana.", "Cerco un buco.", "Vediamo cosa c'è in programma."},
		"home":     {"Do un'occhiata alla casa.", "Un attimo, ci penso io.", "Vediamo cosa vede la telecamera.", "Controllo i dispositivi.", "Subito.", "Un attimo, parlo con la casa."},
		"messages": {"Guardo la tua posta.", "Un attimo, cerco il messaggio.", "Scorro la tua casella.", "Lo scrivo adesso.", "Vediamo chi ha scritto.", "Lo rileggo."},
		"code":     {"Guardo il codice.", "Un attimo, controllo il repository.", "Vediamo cosa è cambiato.", "Lo provo.", "Scorro il codice.", "Guardo la cronologia."},
		"media":    {"Lo faccio subito.", "Ci sto lavorando.", "Ci vuole un attimo, lo sto creando.", "Lo sto mettendo insieme.", "Quasi fatto.", "Un attimo, sta prendendo forma."},
		"other":    {"Mmm, un attimo.", "Dammi un secondo.", "Ci penso io.", "Certo, un secondo.", "Ci sto lavorando.", "Lascia che me ne occupi."},
		"still":    {"Ci sto ancora lavorando.", "Ci sono quasi.", "Ancora un attimo.", "Ci vuole un po'.", "Quasi pronto.", "Sto ancora cercando."},
	},
	"pt": {
		"web":      {"Não sei de cabeça, deixa eu procurar.", "Hum, deixa eu procurar.", "Um momento, vou ver isso.", "Vou fazer uma busca rápida.", "Vamos ver o que eu acho.", "Vou ver as últimas notícias."},
		"files":    {"Deixa eu abrir.", "Um momento, estou lendo.", "Vou procurar nos seus arquivos.", "Deixa eu dar uma olhada.", "Vamos ver o que diz.", "Vou achar o arquivo certo."},
		"data":     {"Hum, deixa eu ver.", "Um momento, vou conferir.", "Vou fazer as contas.", "Vou puxar os dados.", "Vamos ver o que eu tenho.", "Vou checar."},
		"calendar": {"Vou ver sua agenda.", "Um momento, conferindo seus compromissos.", "Vamos ver quando você está livre.", "Vou olhar sua semana.", "Vou achar um horário.", "Vamos ver o que vem por aí."},
		"home":     {"Vou dar uma olhada na casa.", "Um momento, já cuido disso.", "Vamos ver o que a câmera vê.", "Vou checar os aparelhos.", "É pra já.", "Um momento, falando com a casa."},
		"messages": {"Vou ver seu e-mail.", "Um momento, procurando a mensagem.", "Vou olhar sua caixa de entrada.", "Vou escrever agora.", "Vamos ver quem escreveu.", "Vou ler."},
		"code":     {"Vou olhar o código.", "Um momento, conferindo o repositório.", "Vamos ver o que mudou.", "Vou testar.", "Vou percorrer o código.", "Vou ver o histórico."},
		"media":    {"Vou fazer agora.", "Estou trabalhando nisso.", "Leva um momento, estou criando.", "Estou montando.", "Quase pronto.", "Um momento, está tomando forma."},
		"other":    {"Hum, um momento.", "Só um segundo.", "Já cuido disso.", "Claro, um segundo.", "Estou nisso.", "Deixa comigo."},
		"still":    {"Ainda estou nisso.", "Quase lá.", "Só mais um momento.", "Está demorando um pouco.", "Quase pronto.", "Ainda procurando."},
	},
	"ja": {
		"web":      {"すぐには分からないので、調べてみますね。", "えっと、調べてみますね。", "ちょっと調べますね。", "ネットで検索してみます。", "何か見つかるか見てみますね。", "最新の情報を確認しますね。"},
		"files":    {"開いてみますね。", "ちょっと読んでいます。", "ファイルを探してみますね。", "ざっと目を通しますね。", "何が書いてあるか見てみます。", "該当のファイルを探しますね。"},
		"data":     {"えっと、確認しますね。", "ちょっと見てみますね。", "計算してみますね。", "データを出してみます。", "何があるか見てみますね。", "確認します。"},
		"calendar": {"カレンダーを見てみますね。", "ちょっと予定を確認します。", "空いている時間を見てみますね。", "今週の予定を見ますね。", "時間を探してみます。", "これからの予定を見てみますね。"},
		"home":     {"家の様子を見てみますね。", "ちょっと待ってね、やっておきます。", "カメラを見てみますね。", "機器を確認します。", "了解です。", "ちょっと家に聞いてみますね。"},
		"messages": {"メールを見てみますね。", "ちょっとメッセージを探します。", "受信箱を確認しますね。", "今書きますね。", "誰から来たか見てみます。", "読んでみますね。"},
		"code":     {"コードを見てみますね。", "ちょっとリポジトリを確認します。", "何が変わったか見てみます。", "試してみますね。", "コードを追ってみます。", "履歴を見てみますね。"},
		"media":    {"今作りますね。", "作業中です。", "少し時間がかかります、作っています。", "組み立てています。", "もうすぐです。", "ちょっと待ってね、形になってきました。"},
		"other":    {"えっと、少々お待ちください。", "ちょっと待ってくださいね。", "やってみますね。", "はい、少々お待ちを。", "取りかかっています。", "対応しますね。"},
		"still":    {"まだ調べています。", "もう少しです。", "もうちょっと待ってね。", "少し時間がかかっています。", "あと少しです。", "まだ探しています。"},
	},
	"ko": {
		"web":      {"바로는 모르겠어요, 찾아볼게요.", "음, 찾아볼게요.", "잠깐만요, 확인해 볼게요.", "인터넷에서 검색해 볼게요.", "뭐가 있는지 볼게요.", "최신 소식을 확인해 볼게요."},
		"files":    {"열어볼게요.", "잠깐만요, 읽고 있어요.", "파일에서 찾아볼게요.", "훑어볼게요.", "뭐라고 쓰여 있는지 볼게요.", "맞는 파일을 찾아볼게요."},
		"data":     {"음, 확인해 볼게요.", "잠깐만요, 볼게요.", "계산해 볼게요.", "데이터를 가져올게요.", "뭐가 있는지 볼게요.", "확인 중이에요."},
		"calendar": {"캘린더를 볼게요.", "잠깐만요, 일정을 확인할게요.", "언제 시간이 되는지 볼게요.", "이번 주를 볼게요.", "시간을 찾아볼게요.", "다가오는 일정을 볼게요."},
		"home":     {"집을 확인해 볼게요.", "잠깐만요, 처리할게요.", "카메라를 볼게요.", "기기를 확인할게요.", "바로 할게요.", "잠깐만요, 집에 물어볼게요."},
		"messages": {"이메일을 볼게요.", "잠깐만요, 메시지를 찾을게요.", "받은편지함을 볼게요.", "지금 써 볼게요.", "누가 보냈는지 볼게요.", "읽어 볼게요."},
		"code":     {"코드를 볼게요.", "잠깐만요, 저장소를 확인할게요.", "뭐가 바뀌었는지 볼게요.", "실행해 볼게요.", "코드를 따라가 볼게요.", "기록을 볼게요."},
		"media":    {"지금 만들게요.", "작업 중이에요.", "조금 걸려요, 만들고 있어요.", "만들어 가는 중이에요.", "거의 다 됐어요.", "잠깐만요, 모양이 잡히고 있어요."},
		"other":    {"음, 잠시만요.", "잠깐만 기다려 주세요.", "제가 할게요.", "네, 잠깐만요.", "하고 있어요.", "처리해 볼게요."},
		"still":    {"아직 하고 있어요.", "거의 다 됐어요.", "조금만 더요.", "시간이 좀 걸리네요.", "곧 끝나요.", "아직 찾고 있어요."},
	},
	"zh": {
		"web":      {"这个我不太确定，我查一下。", "嗯，我查一下。", "稍等，我找一找。", "我上网搜一下。", "看看能找到什么。", "我看看最新的消息。"},
		"files":    {"我打开看看。", "稍等，我在读。", "我在你的文件里找找。", "我翻一下。", "看看里面写了什么。", "我找一下对应的文件。"},
		"data":     {"嗯，我看一下。", "稍等，我确认一下。", "我算一下。", "我把数据调出来。", "看看我这里有什么。", "我核对一下。"},
		"calendar": {"我看看你的日历。", "稍等，我查一下日程。", "看看你什么时候有空。", "我看看你这周的安排。", "我找个时间。", "看看接下来有什么安排。"},
		"home":     {"我看看家里的情况。", "稍等，我来处理。", "看看摄像头拍到了什么。", "我检查一下设备。", "马上就好。", "稍等，我问问家里。"},
		"messages": {"我看看你的邮件。", "稍等，我找一下那条消息。", "我翻翻你的收件箱。", "我现在来写。", "看看是谁发的。", "我读一下。"},
		"code":     {"我看看代码。", "稍等，我查一下仓库。", "看看改了什么。", "我试一下。", "我顺着代码看看。", "我看看提交记录。"},
		"media":    {"我现在就做。", "正在做。", "需要一点时间，我在生成。", "我在拼起来。", "快好了。", "稍等，正在成形。"},
		"other":    {"嗯，稍等一下。", "请稍等。", "我来处理。", "好的，稍等。", "正在处理。", "交给我吧。"},
		"still":    {"我还在处理。", "快好了。", "再等一下。", "这个要多花点时间。", "马上就好。", "还在找。"},
	},
}
