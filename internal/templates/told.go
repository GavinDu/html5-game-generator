package templates

import (
	"slices"
	"strings"

	"doodlequest/internal/creative"
)

// What a game made from a creator's pictures says when they wrote no story.
// Who the hero is decides how it begins and ends: a dog smells what a cat
// hears. Where the picture was taken decides what is said on the way. A
// world's own words (Pack.Words) fill what is left.
//
// {hero} is what the creator calls their hero, or "the cat"; {goodies} and
// {hazards} are what it is after and what is after it. Every line has to be
// true of any of them, and none says anything about somebody in a picture.

// tales is what each kind of hero says, by subject.
var tales = map[string]creative.Voice{
	"cat": {Open: "{hero} heard something soft land. {goodies}! Everywhere!", Dodge: "{hero} was having a nap, until the {hazards} came.",
		Win: "{hero} got them all, and goes back to napping."},
	"dog": {Open: "{hero} can smell {goodies} from three streets away!", Dodge: "{hero} loves to play, but not with {hazards}!",
		Win: "Tail wagging! {hero} did it!"},
	"small pet": {Open: "{hero}'s cheeks are empty, and it is raining {goodies}!", Dodge: "Tiny paws, quick feet! {hero} runs from the {hazards}.",
		Win: "Cheeks full! {hero} is ready for bed."},
	"rabbit": {Open: "Hop, hop! {hero} spotted {goodies} over the hedge.", Dodge: "Ears up, {hero}! The {hazards} are coming!",
		Win: "One big happy hop for {hero}!"},
	"bird": {Open: "{hero} is building a nest, and only {goodies} will do.", Dodge: "Flap, {hero}! The sky is full of {hazards}!",
		Win: "The best nest in the tree, {hero}!"},
	"horse": {Open: "{hero} shook its mane and raced off after {goodies}.", Dodge: "Gallop, {hero}! Mind the {hazards}!",
		Win: "{hero} gallops home, head held high!"},
	"farm animal": {Open: "The gate was open, and {hero} went looking for {goodies}.", Dodge: "All was calm on the farm, until {hero} met the {hazards}.",
		Win: "The whole farm cheers for {hero}!"},
	"bug": {Open: "Small wings, big plans: {hero} is off to find {goodies}.", Dodge: "{hero} is very small, and the {hazards} are very big!",
		Win: "Small as can be, and {hero} did it all!"},
	"reptile": {Open: "{hero} warmed up in the sun, and now it is time for {goodies}.", Dodge: "Slow and steady? Not today, {hero}! {hazards}!",
		Win: "Slow, steady, and first: {hero} wins!"},
	"fish": {Open: "Blub! {hero} swam up to see all the {goodies}.", Dodge: "Swish your tail, {hero}! Here come the {hazards}!",
		Win: "Bubbles for {hero}, the best swimmer of all!"},
	"sea animal": {Open: "{hero} came up from the deep to look for {goodies}.", Dodge: "Dive, {hero}! The {hazards} are drifting in!",
		Win: "A great big splash for {hero}!"},
	"bear": {Open: "{hero} woke up from a long sleep, dreaming of {goodies}.", Dodge: "{hero} only wanted a nap. Then came the {hazards}!",
		Win: "Big bear hug! {hero} did it!"},
	"penguin": {Open: "Waddle, slide, go! {hero} is after {goodies}.", Dodge: "Slippery feet, {hero}! Mind the {hazards}!",
		Win: "Belly slide of joy! {hero} did it!"},
	"wild animal": {Open: "Quiet in the wild. Then {hero} spotted {goodies}!", Dodge: "Even in the wild, {hero} keeps clear of {hazards}.",
		Win: "The wildest win ever! Well done, {hero}!"},
	"dinosaur": {Open: "Stomp, stomp! {hero} has not eaten for a million years. {goodies}!", Dodge: "Rawr! {hero} is not afraid of {hazards}. Well, a little.",
		Win: "ROAR! {hero} did it!"},
	"animal": {Open: "{hero} pricked up its ears. {goodies}!", Dodge: "Quick now, {hero}! {hazards}!",
		Win: "What a clever one! {hero} did it!"},
	"person": {Open: "One big day, one big plan: {hero} is going to get all the {goodies}.", Dodge: "Ready, {hero}? Here come the {hazards}!",
		Win: "Champion of the day: {hero}!"},
	"sweets": {Open: "{hero} is the talk of the bakery, and needs a few {goodies} on top.", Dodge: "Nobody spoils {hero}! Keep those {hazards} away!",
		Win: "Sweet! {hero} is the star of the table!"},
	"fruit": {Open: "{hero} rolled out of the bowl to see the {goodies}.", Dodge: "Roll, {hero}! The {hazards} are close behind!",
		Win: "Fresh, ripe and first: {hero} wins!"},
	"vegetables": {Open: "{hero} popped out of the ground and saw {goodies} everywhere.", Dodge: "Roots up and run, {hero}! {hazards}!",
		Win: "First prize at the garden show: {hero}!"},
	"meal": {Open: "Dinner is served, but {hero} would rather chase {goodies}.", Dodge: "Not on my plate! {hero} dodges the {hazards}.",
		Win: "Compliments to {hero}!"},
	"food": {Open: "{hero} jumped off the plate to catch {goodies}.", Dodge: "Not on my plate! {hero} dodges the {hazards}.",
		Win: "Delicious work, {hero}!"},
	"drink": {Open: "{hero} is still warm, and {goodies} would be just the thing.", Dodge: "Don't spill a drop, {hero}! {hazards}!",
		Win: "Not a drop spilled! Cheers, {hero}!"},
	"flower": {Open: "{hero} opened its petals, and {goodies} came floating by.", Dodge: "{hero} just opened its petals. Shoo, {hazards}!",
		Win: "{hero} is in full bloom!"},
	"car": {Open: "Engine on, windows down: {hero} is out for {goodies}.", Dodge: "Hands on the wheel! {hero} swerves around the {hazards}.",
		Win: "Honk honk! {hero} takes a lap of honor!"},
	"bike": {Open: "Off the kickstand and away! {hero} is chasing {goodies}.", Dodge: "Lean left, lean right! {hero} rides around the {hazards}.",
		Win: "What a ride! {hero} takes a lap of honor!"},
	"train": {Open: "All aboard! {hero} is picking up {goodies} at every stop.", Dodge: "Choo choo! {hazards} on the line, {hero}!",
		Win: "Right on time! Well done, {hero}!"},
	"aircraft": {Open: "Cleared for take-off! {hero} is flying after {goodies}.", Dodge: "Bumpy skies, {hero}! {hazards} ahead!",
		Win: "A perfect landing for {hero}!"},
	"rocket": {Open: "Three, two, one, lift-off! {hero} is after {goodies}.", Dodge: "Hold on tight, {hero}! {hazards} ahead!",
		Win: "Mission complete, {hero}!"},
	"boat": {Open: "Anchor up! {hero} sets sail to find {goodies}.", Dodge: "Rough seas, {hero}! Steer around the {hazards}!",
		Win: "Safe in the harbor. Well sailed, {hero}!"},
	"ball": {Open: "One big kick, and {hero} went bouncing after {goodies}.", Dodge: "Boing! {hero} bounces clear of the {hazards}.",
		Win: "Goal! {hero} wins the match!"},
	"toy": {Open: "Everyone left the room, so {hero} came to life. {goodies}!", Dodge: "When nobody is looking, {hero} runs from the {hazards}.",
		Win: "Back on the shelf before anyone saw. Well done, {hero}!"},
	"robot": {Open: "Beep. {hero} has one job today: {goodies}.", Dodge: "Warning, {hero}! {hazards} detected!",
		Win: "Beep boop! Task complete, {hero}!"},
	"music": {Open: "{hero} played one note, and {goodies} came dancing down.", Dodge: "Don't miss a beat, {hero}! {hazards}!",
		Win: "Encore! Everyone claps for {hero}!"},
	"book": {Open: "Page one: {hero} sets out to find {goodies}.", Dodge: "Page one: {hero} meets the {hazards}, and runs.",
		Win: "The end. And what an ending, {hero}!"},
	"clothes": {Open: "{hero} fell out of the wardrobe and into a pile of {goodies}.", Dodge: "Laundry day! {hero} hides from the {hazards}.",
		Win: "Looking good, {hero}!"},
	"treasure": {Open: "{hero} was lost for a hundred years. Now it wants its {goodies} back.", Dodge: "Everybody wants {hero}, most of all the {hazards}!",
		Win: "{hero} shines brighter than ever!"},
	"party": {Open: "The party is starting, and {hero} still needs {goodies}!", Dodge: "No {hazards} at this party! Quick, {hero}!",
		Win: "Hip hip hooray for {hero}!"},
	"decorations": {Open: "{hero} is almost ready. Only the {goodies} are missing.", Dodge: "{hero} is up at last. Keep the {hazards} away!",
		Win: "Lights on! {hero} looks wonderful!"},
	"halloween": {Open: "The moon is up, and {hero} is out for {goodies}.", Dodge: "Shh, {hero}! The {hazards} are awake!",
		Win: "{hero} rules the night!"},
	"drawing": {Open: "{hero} jumped right off the paper to get {goodies}!", Dodge: "Run, {hero}! Those {hazards} would rub you out!",
		Win: "{hero} goes up on the fridge, for everyone to see!"},
}

// spots is what is said on the way, by the subject of a picture of
// somewhere. Its first line begins a game whose hero is in no picture.
var spots = map[string]creative.Voice{
	"beach": {Open: "What a beach! {hero} runs along the shore, picking up {goodies}.", Dodge: "What a beach! If only it had no {hazards}, {hero}!",
		Mid: "A wave tickles {hero}'s toes. Keep going!", Near: "One more wave, and that's all of it!"},
	"water": {Open: "The water sparkles, and {hero} has spotted {goodies}.", Dodge: "Careful by the water, {hero}! {hazards}!",
		Mid: "The water is full of light. Halfway there!", Near: "The other side is in sight!"},
	"mountain": {Open: "It is a long way up, and {hero} finds {goodies} on the path.", Dodge: "Mind your step, {hero}! {hazards} up here!",
		Mid: "Halfway up! What a view!", Near: "The top is just ahead!"},
	"forest": {Open: "Between the trees, {hero} has found {goodies}.", Dodge: "Something moves in the trees, {hero}. {hazards}!",
		Mid: "The trees whisper: keep going!", Near: "Sunlight ahead! Nearly there!"},
	"garden": {Open: "It is a lovely day outside, and {hero} is collecting {goodies}.", Dodge: "It was a lovely day outside, until {hero} met the {hazards}.",
		Mid: "The grass is soft, and the day is long.", Near: "The basket is almost full!"},
	"playground": {Open: "First one here! {hero} has the playground, and all the {goodies}.", Dodge: "Tag! The {hazards} are it. Run, {hero}!",
		Mid: "Down the slide and round again!", Near: "One last turn before home time!"},
	"city": {Open: "{hero} came to see the sights, and found {goodies} on every corner.", Dodge: "{hero} came to see the sights, not the {hazards}!",
		Mid: "Everyone at the windows is waving!", Near: "Just around the corner now!"},
	"snow": {Open: "Fresh snow! {hero} leaves footprints all the way to the {goodies}.", Dodge: "Fresh snow! And {hazards}. Careful, {hero}!",
		Mid: "Red nose, warm heart. Keep going!", Near: "Hot cocoa is waiting. Nearly done!"},
	"desert": {Open: "Sand as far as you can see, and {hero} has spotted {goodies}.", Dodge: "The sand is hot, and full of {hazards}! Hurry, {hero}!",
		Mid: "Over one dune, and over the next!", Near: "Is that shade? Nearly there!"},
	"night": {Open: "The stars are out, and {hero} is still up, looking for {goodies}.", Dodge: "The night is quiet. Too quiet, {hero}. {hazards}!",
		Mid: "A shooting star! Make a wish!", Near: "The sun is almost up!"},
	"sky": {Open: "What a sky! {hero} reaches up for the {goodies}.", Dodge: "What a sky! But look out for the {hazards}, {hero}!",
		Mid: "A little breeze helps {hero} along.", Near: "The clouds are parting. Nearly there!"},
	"castle": {Open: "{hero} found an old place full of secrets, and full of {goodies}.", Dodge: "These old walls are full of {hazards}! Quick, {hero}!",
		Mid: "Old stones, big echoes. Halfway!", Near: "The last gate is open!"},
	"room": {Open: "A quiet day at home, until {hero} saw the {goodies}.", Dodge: "A quiet day at home, until {hero} met the {hazards}.",
		Mid: "Over the cushions and under the table!", Near: "Nearly time for the sofa!"},
}

// Told is what a subject says: as a hero (Open, Dodge, Win) and as a place
// (Open, Dodge, Mid, Near).
func (s Subject) Told() creative.Voice {
	if s.Place != "" {
		return spots[s.ID]
	}
	return tales[s.ID]
}

// SubjectNamed finds the subject something goes by ("a red motorcycle" is a
// bike), its last words first.
func SubjectNamed(name string) (Subject, bool) {
	fields := strings.Fields(strings.ToLower(name))
	for from := max(0, len(fields)-3); from < len(fields); from++ {
		for _, form := range singular(strings.Join(fields[from:], " ")) {
			for _, s := range subjects {
				if s.ID != "person" && slices.Contains(s.Words, form) {
					return s, true
				}
			}
		}
	}
	return Subject{}, false
}

// SubjectIn finds the subject a caption speaks of: "my cat Mochi" is a cat.
func SubjectIn(caption string) (Subject, bool) {
	if s, ok := SubjectNamed(caption); ok {
		return s, true
	}
	for _, word := range strings.Fields(caption) {
		if s, ok := SubjectNamed(strings.Trim(word, ".,!?")); ok {
			return s, true
		}
	}
	return Subject{}, false
}

// LookupSubject returns the subject with this ID.
func LookupSubject(id string) (Subject, bool) {
	for _, s := range subjects {
		if s.ID == id {
			return s, true
		}
	}
	return Subject{}, false
}

// Tell is the story of a game made from a creator's pictures: their hero's
// way of beginning and ending, what is said about where they took it, and
// the world's own words for the rest. heroKind and placeKind are subjects,
// "" when no picture shows one.
func Tell(pick Pick, heroKind, placeKind string) creative.Voice {
	out := Voice(pick)
	use := func(v creative.Voice) {
		for _, line := range []struct{ to, from *string }{
			{&out.Open, &v.Open}, {&out.Dodge, &v.Dodge}, {&out.Mid, &v.Mid}, {&out.Near, &v.Near}, {&out.Win, &v.Win}, {&out.Lose, &v.Lose},
		} {
			if *line.from != "" {
				*line.to = *line.from
			}
		}
	}
	if s, ok := LookupSubject(placeKind); ok && s.Place != "" {
		use(s.Told())
	}
	if s, ok := LookupSubject(heroKind); ok && s.Place == "" {
		use(s.Told())
	}
	return out
}

// Faceless reports whether a photo of the subject shows a thing with no face
// of its own, which gets one drawn on when it plays the hero. A toy, a robot
// or a carved pumpkin has one already, and nothing is ever drawn on a person
// or an animal.
func (s Subject) Faceless() bool {
	return s.Handy && !s.Alive && s.Place == "" && s.ID != "toy" && s.ID != "robot" || s.ID == "party"
}
