package automations

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Alert tells its person when a camera sees an animal (#1508), such as a
// bear in the trash. A device trigger, the camera's motion, starts a look:
// a model on this computer that can see names the animal in the picture,
// and only an animal it's for starts a run, whose result is what was seen.
type Alert struct {
	// Animals are the ones to tell about, from Animals, or AnyAnimal alone
	// for all of them. Empty is DefaultAnimals.
	Animals []string `json:"animals"`
}

// AnyAnimal is every animal.
const AnyAnimal = "any"

// OtherAnimal is one Animals doesn't name.
const OtherAnimal = "other"

// Animals are the ones an alert can be for, the ones to be careful around
// first.
var Animals = []string{"bear", "moose", "mountain_lion", "wolf", "boar", "deer", "coyote", "fox", "raccoon", "dog", "cat"}

// DefaultAnimals are the large ones people asked to hear about.
var DefaultAnimals = []string{"bear", "moose", "deer"}

// AlertCooldown is how many seconds after a look the next motion starts
// another: short, so an animal that comes after a branch moved isn't missed.
const AlertCooldown = 20

// Clean puts the animals in Animals' order, once each.
func (a *Alert) Clean() {
	if a == nil {
		return
	}
	var given []string
	for _, id := range a.Animals {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(given, id) {
			given = append(given, id)
		}
	}
	switch {
	case len(given) == 0:
		a.Animals = slices.Clone(DefaultAnimals)
	case slices.Contains(given, AnyAnimal):
		a.Animals = []string{AnyAnimal}
	default:
		slices.SortStableFunc(given, func(x, y string) int { return slices.Index(Animals, x) - slices.Index(Animals, y) })
		a.Animals = given
	}
}

// Validate checks the alert's animals, and that it has a camera to look at
// and a device whose change says when.
func (a *Alert) Validate(cams []Camera, t *Trigger) error {
	if a == nil {
		return nil
	}
	for _, id := range a.Animals {
		if id != AnyAnimal && !slices.Contains(Animals, id) {
			return fmt.Errorf("%q is not an animal an alert can be for", id)
		}
	}
	if len(cams) != 1 {
		return fmt.Errorf("an animal alert looks at one camera")
	}
	if t == nil || t.Kind != TriggerDevice {
		return fmt.Errorf("an animal alert starts from a device, such as its camera's motion")
	}
	return nil
}

// Wants reports an animal the alert is for.
func (a *Alert) Wants(animal string) bool {
	if a == nil || animal == "" {
		return false
	}
	return slices.Contains(a.Animals, AnyAnimal) || slices.Contains(a.Animals, animal)
}

// Sighting is an animal a camera saw.
type Sighting struct {
	Animal string
	// Text says what was seen, in the automation's language.
	Text      string
	PictureID string
	ModelID   string
}

// SightingFrom is the sighting that started a run, or nil.
func SightingFrom(ctx context.Context) *Sighting {
	c, _ := ctx.Value(changeKey{}).(Found)
	return c.Sighting
}
