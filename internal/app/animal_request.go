package app

import (
	"regexp"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/internal/connectors"
	"github.com/yeixio/toskar-core/internal/locale"
)

// Reading a request to be told about an animal a camera sees, such as "tell
// me when a bear gets in the trash" (#1508).

// cameraWordsRe finds a request about what a camera sees, in the App
// languages, or, in English, about what's outside.
var cameraWordsRe = regexp.MustCompile(`(?i)camera|cámara|caméra|kamera|telecamera|câmera|カメラ|카메라|摄像|攝影機|監視器|相机|相機|\boutside\b|\byard\b|\bdriveway\b|\bporch\b|\bgarden\b|\btrash\b|\bgarbage\b`)

// animalWordsRe finds a request about animals in general.
var animalWordsRe = regexp.MustCompile(`(?i)\banimals?\b|\bwildlife\b|\btiere?\b|\banimal(es|e|i)\b|\banimaux\b|\banimais\b|動物|동물|动物`)

// animalWords are other English forms of the animals' names.
var animalWords = map[string]string{
	"mountain_lion": "mountain lions?|cougars?|pumas?", "wolf": "wolf|wolves", "boar": "boars?|wild pigs?", "coyote": "coyotes?",
	"fox": "fox(es)?", "bear": "bears?", "moose": "moose", "deer": "deer", "raccoon": "rac+oons?", "dog": "dogs?", "cat": "cats?",
}

// namesAnimal reports a request that names an animal, in English or lang.
func namesAnimal(text, animal, lang string) bool {
	if words := animalWords[animal]; words != "" && regexp.MustCompile(`(?i)\b(`+words+`)\b`).MatchString(text) {
		return true
	}
	name := strings.ToLower(locale.T(lang, "automations:animals.kinds."+animal, nil))
	if name == "" || strings.Contains(name, ":") {
		return false
	}
	text = strings.ToLower(text)
	if strings.HasPrefix(lang, "ja") || strings.HasPrefix(lang, "ko") || strings.HasPrefix(lang, "zh") {
		return strings.Contains(text, name)
	}
	// The word, or it with a plural's ending.
	return regexp.MustCompile(`(^|\PL)` + regexp.QuoteMeta(name) + `\pL{0,2}($|\PL)`).MatchString(text)
}

// animalRequest reads a request about an animal a camera sees, when a
// camera that notices motion is connected: the camera it names, or the
// first. ok is false for any other request.
func animalRequest(text string, devices []connectors.Device, lang string) (automations.ParsedRequest, bool) {
	var animals []string
	for _, animal := range automations.Animals {
		if namesAnimal(text, animal, lang) {
			animals = append(animals, animal)
		}
	}
	if len(animals) == 0 && animalWordsRe.MatchString(text) {
		animals = []string{automations.AnyAnimal}
	}
	if len(animals) == 0 {
		return automations.ParsedRequest{}, false
	}
	var cam, motion connectors.Device
	found, named := false, false
	for _, d := range devices {
		if d.Kind != connectors.KindCamera {
			continue
		}
		m, ok := motionOf(devices, d)
		if !ok {
			continue
		}
		says := d.Name != "" && strings.Contains(strings.ToLower(text), strings.ToLower(d.Name))
		if !found || (says && !named) {
			cam, motion, found, named = d, m, true, says
		}
	}
	if !found || (!named && !cameraWordsRe.MatchString(text)) {
		return automations.ParsedRequest{}, false
	}
	in := alertInput(cam, motion, slices.Clone(animals), lang)
	return automations.ParsedRequest{Name: in.Name, Prompt: in.Prompt, Schedule: in.Schedule, Notification: in.Notification,
		Notes: []string{}, Trigger: in.Trigger, Cameras: in.Cameras, Alert: in.Alert}, true
}
