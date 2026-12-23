### Added

- Watch Toskar's browser live in the chat, and take over when it needs you. When Toskar opens a page, a panel shows it with what Toskar is doing. **Take over** lets you click and type on the page, for example to sign in, and **Hand back** lets Toskar go on from there. Toskar asks by itself at a sign-in, a CAPTCHA, or a field it never fills in. **Stop** ends the reply and closes the browser with its sign-ins. In the web and desktop app. (#1370)
- API: `GET` and `DELETE /conversations/{id}/browser`, and `POST` `take-over`, `hand-back` and `input` under it (contract 1.177).

### Fixed

- A link or script that opens a new window in Toskar's browser now opens in the same page, so it is held to the same address checks. (#1370)
