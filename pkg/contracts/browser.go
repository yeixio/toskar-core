package contracts

// BrowserView is a chat's browser page as a person watches it (#1370).
type BrowserView struct {
	Open bool `json:"open"`
	// Version grows with each change. Ask with it to wait for the next.
	Version int64  `json:"version"`
	URL     string `json:"url,omitempty"`
	Title   string `json:"title,omitempty"`
	// Doing is what Toskar is doing there: opening, clicking, typing,
	// reading, or "" between steps. Target is what it does it to.
	Doing  string `json:"doing,omitempty"`
	Target string `json:"target,omitempty"`
	// Asked is what Toskar asks the person to take over for.
	Asked string `json:"asked,omitempty"`
	// TakenOver is set while the person has the page, and Toskar waits.
	TakenOver bool `json:"taken_over"`
	// Frame is a JPEG picture of the page in base64, when it's newer than
	// the version asked with. Width and Height are the page's size, which
	// clicks are measured in.
	Frame  string  `json:"frame,omitempty"`
	Width  float64 `json:"width,omitempty"`
	Height float64 `json:"height,omitempty"`
}

// BrowserInput is one thing a person did on a page they took over.
type BrowserInput struct {
	// Type is move, down, up, wheel, keydown, keyup, text, back, or reload.
	Type string `json:"type"`
	// Where on the page, for the mouse.
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Button string  `json:"button,omitempty"`
	Clicks int64   `json:"clicks,omitempty"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	// A key as the browser names it, and what it types.
	Key     string `json:"key,omitempty"`
	Code    string `json:"code,omitempty"`
	KeyCode int64  `json:"key_code,omitempty"`
	Text    string `json:"text,omitempty"`
	// Modifiers adds up Alt 1, Ctrl 2, Meta 4, and Shift 8.
	Modifiers int64 `json:"modifiers,omitempty"`
}

// BrowserInputRequest is what a person did, in order.
type BrowserInputRequest struct {
	Events []BrowserInput `json:"events"`
}
