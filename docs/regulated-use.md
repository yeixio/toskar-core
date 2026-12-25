# Using Toskar for regulated work

Medical practices, law firms, schools, and others handle information that laws or professional rules protect. Toskar runs models on your own computers, which helps, but no software makes a workplace compliant by itself. This guide says what Toskar can do, what you still have to do, and where Toskar falls short.

This isn't legal advice, and Toskar isn't certified for any of these rules. Check your own duties with a lawyer or compliance adviser. The rules below were last checked on 25 December 2026.

## What to set up first

1. **Encrypt the disk.** Toskar doesn't encrypt its database or files itself. Turn on FileVault, BitLocker, or LUKS. Settings → **Your data stays private** says whether it's on. Backups made in Settings → Chats & history → **Backup** are encrypted with your passphrase; a copy of the data folder made any other way isn't.
2. **Install what you need**, such as models and voices. The next step stops downloads.
3. **Turn on Nothing leaves this computer** in Settings → Privacy & security. Web search, services on the internet, paired computers, and access from away are refused ([details and limits](privacy.md#nothing-leaves-this-computer)). Block this computer's internet access in your firewall as well, so it doesn't depend on Toskar alone.
4. **Give each person their own sign-in** in Settings → People, with the role they need. Members can't read each other's chats. See [What people may use](people.md).
5. **Turn on Sign out when unused** in the same place ([details](privacy.md#signing-out-when-unused)). On the computer Toskar runs on, someone who hasn't signed in counts as the Owner. Keep that computer where only the right people reach it, and have it lock its own screen.
6. **Turn on the Access record** ([what it has, and what it doesn't](privacy.md#access-record)). Decide who reads it and how often, and keep copies of its CSV file elsewhere.
7. **Decide how long chats are kept.** Settings → Chats & history → **Delete old chats automatically** ([what stays](privacy.md#deleting-old-chats-automatically)). First check whether you have to keep some records, for example for a lawsuit.
8. **Use `https://` addresses** for other computers and phones on your network. Toskar still answers plain HTTP on that port.
9. **Make a medical or legal profile** for the work, below, and connect your own documents to it.

## Medical and legal profiles

Profiles → **Create profile** offers **Medical work** and **Legal work**. For a profile you already have, use **Careful answers for** on its Topics tab. With either:

- The model is told to name the document each fact comes from, to say first when your documents don't cover a question, and to keep general knowledge apart.
- It's told not to state a diagnosis, a treatment, or a legal conclusion as settled, and not to make up a dose, a case, or a citation.
- Toskar puts a note under every answer: "Not a substitute for clinical judgment." or "Not legal advice; verify citations." Toskar adds it, not the model. It's kept with the chat and in chats exported as Markdown. It isn't read aloud.
- When a connected document doesn't match the message, the note says so.
- A profile made from the template has no web tools and doesn't use memories, so one patient's or client's details don't reach another's chat through them.

A model can still ignore what it's told and be wrong, with a source beside it. Open the source and check. Toskar doesn't check that a case is real or that a dose is right.

## HIPAA (health care in the United States)

The [Security Rule](https://www.hhs.gov/hipaa/for-professionals/security/laws-regulations) covers electronic health information that identifies a patient. An update proposed in January 2025 would make encryption and other steps stricter. In July 2026 its final version was [put off to July 2027](https://www.fiercehealthcare.com/health-tech/feds-push-back-hipaa-security-rule-overhaul-july-2027), so check whether that has changed.

| Safeguard | What Toskar has | What you still do |
| --- | --- | --- |
| Access control, 45 CFR 164.312(a) | A sign-in for each person, roles, sign out when unused, private chats | Give out and take away accounts, plan for emergencies, encrypt the disk |
| Audit controls, 164.312(b) | Access record, What left this computer | Turn it on, review it, keep copies outside this computer |
| Integrity, 164.312(c) | Entries in the access record can't be changed in Toskar | Turn on backups, test restoring, limit who can use the computer's own account |
| Authentication, 164.312(d) | Passwords, or your own sign-in service (OpenID Connect or a proxy), which can ask for a second factor | Password rules, and no shared accounts |
| Transmission security, 164.312(e) | HTTPS on your network, TLS between paired computers | Use `https://`, and keep the network yours |
| Administrative, 164.308 | Nothing: this is your work | Risk analysis, a security official, training, incident and contingency plans, agreements with business associates |
| Physical, 164.310 | Nothing: this is your work | Where the computer stands, who reaches it, wiping disks before they're thrown away |

- **Business associates:** with Nothing leaves this computer on and no addresses allowed, Toskar sends Yeix, which makes it, no patient information. If you turn on a service that does receive it, such as an external model server, email, or web search, you may need an agreement with that service first.
- **Encryption and breaches:** HHS says information counts as secured when it's [encrypted to the standards it names](https://www.hhs.gov/hipaa/for-professionals/breach-notification/guidance/index.html) and the key wasn't taken too. Confirm that your disk encryption and network settings meet them.
- **Six years:** the documentation the rule asks for is kept for six years (164.316(b)(2)). The access record starts with that time. The rule doesn't set how long to keep medical records; state law often does.
- **Building a product:** if you build something for clinicians on top of Toskar, read the FDA's [guidance on clinical decision support software](https://www.fda.gov/regulatory-information/search-fda-guidance-documents/clinical-decision-support-software) (January 2026). It says when such software is a medical device.

## Law firms

The American Bar Association's [Formal Opinion 512](https://thebarexaminer.ncbex.org/article/fall-2024/generative-artificial-intelligence-tools/) (July 2024) applies its Model Rules to generative AI. Your state's own rules decide.

- **Competence (Rule 1.1):** know what the tool can and can't do, and check its output as far as the task needs. Models make up cases and quotations, so look up every citation.
- **Confidentiality (Rule 1.6):** the opinion asks for a client's informed consent before their information goes into a tool that learns from it and could show it to others. Toskar's models don't learn from chats. These features do carry information further inside your firm, so decide on them on purpose:
  - a specialized AI trained on client documents;
  - memories an Admin marks **For everyone**;
  - shared projects and shared knowledge, which can cross an ethical wall between matters.
- **Supervision (Rules 5.1 and 5.3):** set a policy for how the firm uses it, and train people.
- **Clients and fees (Rules 1.4 and 1.5):** you may have to tell clients that you use it, and you bill only the time you spend.

## Other rules

- **GDPR (European Union):** health data is a special category (Article 9) that needs its own legal ground. You're the controller of what's in your Toskar. Running it yourself means no processor for that part, but you still need a purpose, a time limit, and a way to answer requests to see or delete data. Deleting a chat, memory, or source removes it from Toskar, not from backups. You may need an impact assessment (Article 35).
- **FERPA (schools in the United States):** education records may be shown only to people allowed to see them. Give staff their own accounts, and keep students' accounts as Visitors without access to those sources.
- **GLBA (financial services in the United States):** the FTC's Safeguards Rule asks for a written security program, access controls, encryption, and a second factor for anyone who reaches customer information. Toskar's own passwords have no second factor, so use a sign-in service that does.
- **SOC 2:** this is a report by an auditor about your organization, not about a program. The access record's CSV file, roles, and these settings can serve as evidence.

## Where Toskar falls short

- It doesn't encrypt its own database or files, except private notes, and encrypts only the backups it makes itself.
- At the computer it runs on, someone who hasn't signed in counts as the Owner.
- Its own passwords have no second factor.
- Someone with that computer's own account can read and change its files.
- Knowledge and files outside chats aren't deleted on a schedule.
- Apps that chat through the OpenAI-compatible API aren't in the access record.

## For people who write about Toskar

Don't call Toskar "HIPAA compliant", "HIPAA certified", or anything like it. Say that it's designed to keep data on your computers, and link this page.
