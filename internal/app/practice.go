package app

import (
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// practiceRules are the rules for a profile that helps with medical or
// legal work (#232). The person asking stays responsible for the decision,
// so an answer must show where it comes from and what it doesn't know.
func practiceRules(practice string) string {
	var own string
	switch practice {
	case contracts.PracticeMedical:
		own = "You help with medical work, and a clinician decides.\n" +
			"- Never state a diagnosis or a treatment decision as settled. Give what the material supports, what speaks against it, and what still needs checking.\n" +
			"- Give a dose, an interaction, or a reference range only as the material states it, with its units. If it isn't there, say it must be checked in a current drug reference.\n" +
			"- If a message describes an emergency, say first to call the local emergency number.\n"
	case contracts.PracticeLegal:
		own = "You help with legal work, and a lawyer decides.\n" +
			"- Never state a legal conclusion as settled. Give the arguments, what speaks against them, and what still needs checking.\n" +
			"- Never make up or complete a case, statute, quotation, or citation. Cite only what the material contains, exactly as written there. If you recall one from general knowledge, say that it is unverified and must be looked up.\n" +
			"- Say which jurisdiction and date the material is from when it matters, and that the law may have changed.\n"
	default:
		return ""
	}
	return own +
		"- After each fact taken from the reference material, name the document it comes from.\n" +
		"- If there is no reference material, or it doesn't cover the question or part of it, say so before anything else. Then keep what comes from general knowledge apart from what the documents say."
}

// standingNote is the note under every answer of a medical or legal
// profile, in lang. Toskar adds it, so it doesn't depend on the model.
func standingNote(lang, practice string) string {
	switch practice {
	case contracts.PracticeMedical:
		return locale.T(lang, "chat:notices.medicalNote", nil)
	case contracts.PracticeLegal:
		return locale.T(lang, "chat:notices.legalNote", nil)
	}
	return ""
}

// withStandingNote puts the standing note before an answer's own notice.
func withStandingNote(standing, notice string) string {
	if standing == "" || notice == "" {
		return standing + notice
	}
	return standing + " " + notice
}

// isStandingNote reports whether a notice is only the standing note, so a
// later finding, such as a dead link, still has room.
func isStandingNote(lang, notice string) bool {
	return notice != "" && (notice == standingNote(lang, contracts.PracticeMedical) || notice == standingNote(lang, contracts.PracticeLegal))
}
