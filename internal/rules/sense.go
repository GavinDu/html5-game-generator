package rules

import "strings"

// How large things are in real life, as far as a game shows it: a berry is
// drawn a little smaller than its place in the game allows and a castle a
// little larger. Whatever is on neither list is middle-sized.

// Judge is asked, once for a game, how large the things are that no list here
// knows: -1 is small enough for a pocket, 1 is larger than a person, 0 is in
// between. It is the only rule a language model may answer, it is off unless
// a server configures one (pipeline.Runner.ConfigureJudge), and a wrong or
// missing answer moves a picture by a tenth and nothing else.
type Judge func(names []string) map[string]int

var small = words(`acorn ant apple banana bee berry blueberry bug butterfly button cake candy carrot cherry chick coin
	cookie crab crystal cupcake diamond donut egg feather flower fly frog gem grape hamster heart jewel key
	ladybug leaf lemon marble mouse mushroom nut orange peanut pearl petal pebble pill plum ring seashell shell
	shrimp snail snowflake spider star strawberry sweet treat worm`)

var large = words(`barn bear boat boulder bridge building bus cabin camel car castle cliff cow crane dinosaur
	dragon elephant ferry giant giraffe helicopter hippo horse house iceberg island lighthouse lorry
	motorcycle motorbike mountain palace pagoda palm plane rhino rocket ship shark storm temple tent tower
	tractor train tram tree truck van volcano whale windmill`)

func words(list string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(list) {
		out[w] = true
	}
	return out
}

// LifeSize is how large a thing is by its name: -1, 0 or 1. known is false when
// no list has it.
func LifeSize(name string) (size int, known bool) {
	fields := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return (r < 'a' || r > 'z') && r < 128 })
	// The last word says what a thing is: a car key is a key.
	for i := len(fields) - 1; i >= 0; i-- {
		for _, w := range []string{fields[i], strings.TrimSuffix(fields[i], "s"), strings.TrimSuffix(fields[i], "es"), strings.TrimSuffix(fields[i], "ies") + "y"} {
			switch {
			case small[w]:
				return -1, true
			case large[w]:
				return 1, true
			}
		}
	}
	return 0, false
}
