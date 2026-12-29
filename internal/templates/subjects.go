package templates

import (
	"doodlequest/internal/creative"
	"doodlequest/internal/recipe"
)

// A creator's own pictures decide what the guided flow offers. Subjects are
// what a picture can show, and which answers go with each: a cat goes after
// fish and is no friend of the vacuum cleaner. Lines are the words that put
// it together. Both are served with the questions (GET /v1/templates), and
// the client matches them on the device, so what a picture shows is never
// sent (docs/GUIDED_FLOW.md).
//
// Only plain things are listed. Nothing here says who somebody is, or
// anything about their health, faith, background or means, and a client
// leaves alone whatever is not listed.

// Subject is one thing a picture can show.
type Subject struct {
	// ID is also what it is called: "Picked to go with the …".
	ID string
	// Words are the names it goes by: what image recognition calls it and
	// what a creator would. A picture shows the subject when all words of
	// any of them are there ("ice cream").
	Words []string
	// Alive ones make a hero or a friend, and are never collected or
	// avoided for being what they are.
	Alive bool
	// Handy ones are as good to collect as to play as.
	Handy bool
	// Broad ones say less than anything else in the same picture ("animal"
	// next to "dog"), and count only when they are all there is.
	Broad bool
	// Place finishes "It happens …" for a picture of somewhere.
	Place string
	// Goes lists, by question, the answers that go with it, best first.
	Goes map[string][]string
}

type goes = map[string][]string

var subjects = []Subject{
	// Pets and other animals.
	{ID: "cat", Alive: true, Words: []string{"cat", "kitten", "kitty", "feline", "adult cat"}, Goes: goes{
		"play": {"dodge", "run", "grow", "quest"}, "pack": {"home", "garden", "snack"}, "catch": {"more/fish", "more/yarn", "snack/cookie"},
		"dodge": {"more/vacuum", "more/puddle", "garden/cloud"}, "hero": {"more/cat"}, "meet": {"more/dog", "snack/hamster"},
		"trail": {"meadow", "hollow", "sweets"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"sticker", "cozy"}}},
	{ID: "dog", Alive: true, Words: []string{"dog", "puppy", "doggy", "pup", "canine", "hound", "terrier", "poodle", "bulldog", "beagle", "corgi", "husky", "dachshund", "chihuahua", "pug", "retriever", "sheepdog", "australian shepherd", "collie", "basenji", "basset", "bichon", "dalmatian", "doberman", "german shepherd", "greyhound", "irish wolfhound", "malamute", "malinois", "mastiff", "newfoundland", "pitbull", "pomeranian", "ridgeback", "rottweiler", "saint bernard", "schnauzer", "spaniel", "vizsla", "weimaraner"}, Goes: goes{
		"play": {"run", "dodge", "quest", "grow"}, "pack": {"garden", "forest", "beach"}, "catch": {"more/bone", "more/ball", "snack/cookie"},
		"dodge": {"more/puddle", "more/vacuum", "more/bee"}, "hero": {"more/dog"}, "meet": {"more/cat", "garden/bunny"},
		"trail": {"meadow", "hollow", "snowfield"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"sticker", "drawn"}}},
	{ID: "small pet", Alive: true, Words: []string{"hamster", "guinea pig", "gerbil", "mouse", "chinchilla", "rodent", "ferret", "rat"}, Goes: goes{
		"play": {"grow", "dodge", "sort"}, "pack": {"home", "garden", "snack"}, "catch": {"snack/cookie", "garden/carrot", "more/apple"},
		"dodge": {"more/vacuum", "snack/pepper"}, "hero": {"snack/hamster"}, "meet": {"garden/bunny", "more/cat"},
		"trail": {"sweets", "meadow"}, "surprise": {"golden"}, "style": {"cozy", "sticker"}}},
	{ID: "rabbit", Alive: true, Words: []string{"rabbit", "bunny", "hare"}, Goes: goes{
		"play": {"dodge", "run", "wander"}, "pack": {"garden", "forest"}, "catch": {"garden/carrot", "garden/strawberry", "more/flower"},
		"dodge": {"garden/cloud", "more/puddle"}, "hero": {"garden/bunny"}, "meet": {"snack/hamster", "more/bear"},
		"trail": {"meadow", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"cozy", "sticker"}}},
	{ID: "bird", Alive: true, Words: []string{"bird", "parrot", "parakeet", "budgie", "chicken", "rooster", "duck", "goose", "owl", "pigeon", "gull", "flamingo", "swan", "peacock", "hummingbird", "dove", "ostrich", "toucan", "cockatoo", "eagle", "heron", "pelican", "peregrine", "raptor", "raven", "sandpiper", "sparrow", "stork", "vulture", "woodpecker", "poultry"}, Goes: goes{
		"play": {"catch", "dodge", "pop"}, "pack": {"garden", "forest", "city"}, "catch": {"more/leaf", "garden/strawberry", "more/apple"},
		"dodge": {"garden/cloud", "more/bolt"}, "hero": {"snow/cub"}, "meet": {"more/frog", "garden/bunny"},
		"trail": {"meadow", "hollow"}, "surprise": {"golden"}, "style": {"drawn", "sticker"}}},
	{ID: "horse", Alive: true, Words: []string{"horse", "pony", "foal", "donkey", "unicorn", "zebra", "equestrian"}, Goes: goes{
		"play": {"run", "quest", "dodge"}, "pack": {"garden", "forest", "snow"}, "catch": {"more/apple", "garden/carrot", "more/flower"},
		"dodge": {"more/puddle", "garden/cloud"}, "hero": {"more/unicorn"}, "meet": {"garden/bunny", "more/dog"},
		"trail": {"meadow", "hollow", "castle"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"drawn", "cozy"}}},
	{ID: "farm animal", Alive: true, Words: []string{"cow", "pig", "sheep", "goat", "ram", "llama", "calf", "lamb"}, Goes: goes{
		"play": {"grow", "sort", "run"}, "pack": {"garden"}, "catch": {"more/apple", "garden/carrot", "more/flower"},
		"dodge": {"more/puddle", "garden/cloud", "more/bee"}, "hero": {"garden/bunny"}, "meet": {"more/dog", "garden/bunny"},
		"trail": {"meadow", "hollow"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"cozy", "sticker"}}},
	{ID: "bug", Alive: true, Words: []string{"butterfly", "ladybug", "bee", "dragonfly", "caterpillar", "insect", "snail", "moth", "ant", "beetle", "spider", "arthropods", "arachnid", "scarab", "centipede", "millipede", "scorpion", "worm", "gastropod"}, Goes: goes{
		"play": {"pop", "wander", "dodge"}, "pack": {"garden", "forest"}, "catch": {"more/flower", "more/leaf", "garden/strawberry"},
		"dodge": {"garden/cloud", "more/puddle", "more/spider"}, "hero": {"more/frog"}, "meet": {"more/frog", "garden/bunny"},
		"trail": {"meadow", "hollow"}, "surprise": {"golden"}, "style": {"drawn", "neon"}}},
	{ID: "reptile", Alive: true, Words: []string{"turtle", "tortoise", "lizard", "gecko", "iguana", "chameleon", "snake", "crocodile", "alligator", "frog", "toad", "reptile", "amphibian", "python", "rattlesnake", "snake other"}, Goes: goes{
		"play": {"quest", "dodge", "grow"}, "pack": {"garden", "forest", "beach"}, "catch": {"more/leaf", "more/flower", "ocean/shell"},
		"dodge": {"more/bee", "garden/cloud"}, "hero": {"ocean/turtle", "more/frog"}, "meet": {"more/frog", "more/dino"},
		"trail": {"meadow", "reef", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"drawn", "pixel"}}},
	{ID: "fish", Alive: true, Words: []string{"fish", "goldfish", "clownfish", "angelfish", "aquarium", "fishtank", "fishbowl", "seahorse", "stingray", "lionfish", "koi", "guppy", "barracuda", "swordfish", "trout", "sunfish"}, Goes: goes{
		"play": {"grow", "dodge", "wander"}, "pack": {"ocean"}, "catch": {"ocean/starfish", "ocean/shell", "more/pearl"},
		"dodge": {"ocean/jellyfish", "more/crab"}, "hero": {"more/seahorse", "ocean/turtle"}, "meet": {"more/octopus", "ocean/turtle"},
		"trail": {"reef", "kelp", "grotto", "castle"}, "surprise": {"golden"}, "style": {"drawn", "neon"}}},
	{ID: "sea animal", Alive: true, Words: []string{"dolphin", "whale", "shark", "octopus", "crab", "jellyfish", "seal", "sea lion", "lobster", "cetacean", "cephalopod", "starfish", "orca", "sealion", "walrus", "otter", "mollusk", "urchin", "clam"}, Goes: goes{
		"play": {"grow", "quest", "dodge"}, "pack": {"ocean"}, "catch": {"more/fish", "ocean/shell", "more/pearl"},
		"dodge": {"ocean/jellyfish", "more/crab"}, "hero": {"ocean/turtle", "more/octopus"}, "meet": {"more/seahorse", "ocean/turtle"},
		"trail": {"reef", "kelp", "grotto", "castle"}, "surprise": {"golden"}, "style": {"drawn", "sticker"}}},
	{ID: "bear", Alive: true, Words: []string{"bear", "panda", "polar bear", "koala"}, Goes: goes{
		"play": {"grow", "quest", "dodge"}, "pack": {"forest", "snow", "garden"}, "catch": {"more/fish", "garden/strawberry", "more/apple"},
		"dodge": {"more/bee", "snow/icicle"}, "hero": {"more/bear", "snow/cub"}, "meet": {"garden/bunny", "more/penguin"},
		"trail": {"snowfield", "meadow", "hollow"}, "surprise": {"heart"}, "style": {"cozy", "sticker"}}},
	{ID: "penguin", Alive: true, Words: []string{"penguin", "puffin"}, Goes: goes{
		"play": {"dodge", "run", "grow"}, "pack": {"snow", "ocean"}, "catch": {"more/fish", "snow/snowflake"},
		"dodge": {"snow/icicle", "ocean/jellyfish"}, "hero": {"more/penguin"}, "meet": {"snow/cub", "ocean/turtle"},
		"trail": {"snowfield", "reef"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"sticker", "pixel"}}},
	{ID: "wild animal", Alive: true, Words: []string{"elephant", "lion", "tiger", "giraffe", "monkey", "gorilla", "zoo", "safari", "deer", "fox", "squirrel", "raccoon", "hedgehog", "kangaroo", "cheetah", "leopard", "hippopotamus", "rhinoceros", "camel", "wolf", "elk", "moose", "sloth", "skunk", "bison", "bobcat", "cougar", "hyena", "lemur", "lynx", "porcupine", "boar", "marsupial", "ungulates"}, Goes: goes{
		"play": {"quest", "run", "grow"}, "pack": {"forest", "garden", "snow"}, "catch": {"more/leaf", "more/apple", "more/flower"},
		"dodge": {"more/bee", "more/puddle", "more/spider"}, "hero": {"more/bear"}, "meet": {"garden/bunny", "more/frog"},
		"trail": {"meadow", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"drawn", "sticker"}}},
	{ID: "dinosaur", Alive: true, Words: []string{"dinosaur", "dino", "dragon", "rex"}, Goes: goes{
		"play": {"grow", "dodge", "run"}, "pack": {"forest", "spooky", "space"}, "catch": {"more/leaf", "more/apple", "more/gem"},
		"dodge": {"more/fire", "space/asteroid", "more/bolt"}, "hero": {"more/dino", "more/dragon"}, "meet": {"more/dragon", "ocean/turtle"},
		"trail": {"meadow", "hollow", "moon"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"pixel", "sticker"}}},
	{ID: "animal", Alive: true, Broad: true, Words: []string{"animal", "mammal", "pet"}, Goes: goes{
		"play": {"dodge", "quest", "grow"}, "pack": {"garden", "forest"}, "catch": {"more/apple", "more/leaf", "snack/cookie"},
		"dodge": {"more/puddle", "garden/cloud"}, "hero": {"garden/bunny"}, "meet": {"more/dog", "more/cat"},
		"trail": {"meadow", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"sticker", "cozy"}}},
	// People, all alike. A client matches this one when a picture has
	// somebody in it, and says nothing about them.
	{ID: "person", Alive: true, Words: []string{"person", "people"}, Goes: goes{
		"play": {"run", "quest", "dodge", "catch"}, "pack": {"garden", "beach", "city"}, "catch": {"more/heart", "space/star", "more/balloon"},
		"dodge": {"more/sock", "more/puddle", "garden/cloud"}, "hero": {"more/explorer"}, "meet": {"more/dog", "more/robot"},
		"trail": {"meadow", "sweets", "castle"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"sticker", "drawn"}}},

	// Food.
	{ID: "sweets", Handy: true, Words: []string{"cake", "birthday cake", "cupcake", "cookie", "candy", "chocolate", "ice cream", "donut", "doughnut", "dessert", "pastry", "brownie", "pie", "waffle", "pancake", "lollipop", "marshmallow", "frozen dessert", "macaron", "cheesecake", "muffin", "biscuit", "baked goods", "baklava", "cake regular", "candy other", "caramel", "chocolate chip", "crepe", "croissant", "flan", "fruitcake", "gingerbread", "honey", "jello", "popsicle", "pudding", "scone", "souffle", "strudel", "taffy", "tiramisu", "biscotti", "yogurt"}, Goes: goes{
		"play": {"catch", "sort", "pop", "dodge"}, "pack": {"snack", "home"}, "catch": {"snack/cupcake", "snack/cookie", "spooky/candy"},
		"dodge": {"snack/pepper", "more/bee"}, "hero": {"snack/hamster", "more/bear"}, "meet": {"snack/hamster", "more/bear"},
		"trail": {"sweets", "castle"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "sticker"}}},
	{ID: "fruit", Handy: true, Words: []string{"fruit", "apple", "banana", "strawberry", "orange", "grape", "watermelon", "berry", "blueberry", "raspberry", "cherry", "peach", "pear", "pineapple", "mango", "lemon", "kiwi", "melon", "citrus fruit", "apricot", "blackberry", "cantaloupe", "cranberry", "durian", "fig", "grapefruit", "guava", "honeydew", "lime", "lychee", "mandarine", "nectarine", "papaya", "passionfruit", "persimmon", "plum", "pomegranate", "starfruit", "avocado", "coconut"}, Goes: goes{
		"play": {"sort", "catch", "whack", "pop"}, "pack": {"garden", "snack"}, "catch": {"garden/strawberry", "more/apple", "garden/carrot"},
		"dodge": {"more/bee", "garden/cloud"}, "hero": {"garden/bunny", "snack/hamster"}, "meet": {"garden/bunny", "more/frog"},
		"trail": {"meadow", "sweets"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"sticker", "cozy"}}},
	{ID: "vegetables", Handy: true, Words: []string{"vegetable", "carrot", "tomato", "broccoli", "corn", "salad", "lettuce", "potato", "pepper veggie", "cucumber", "onion", "eggplant", "peas", "mushroom", "artichoke", "asparagus", "bean", "beet", "bell pepper", "cauliflower", "celery", "garlic", "green beans", "leek", "radish", "spinach", "zucchini"}, Goes: goes{
		"play": {"sort", "whack", "catch"}, "pack": {"garden", "snack"}, "catch": {"garden/carrot", "more/apple", "garden/strawberry"},
		"dodge": {"snack/pepper", "more/bee"}, "hero": {"garden/bunny"}, "meet": {"garden/bunny", "snack/hamster"},
		"trail": {"meadow", "sweets"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"sticker", "cozy"}}},
	{ID: "meal", Handy: true, Words: []string{"pizza", "hamburger", "burger", "sandwich", "pasta", "spaghetti", "noodles", "ramen", "sushi", "taco", "burrito", "french fries", "hotdog", "soup", "rice", "dumpling", "steak", "meat", "bread", "bagel", "egg", "cheese", "omelet", "curry", "popcorn", "bacon", "beef", "biryani", "casserole", "cereal", "falafel", "fries", "gyoza", "ham", "hummus", "kebab", "meatball", "naan", "nachos", "oatmeal", "paella", "pretzel", "quesadilla", "risotto", "salami", "samosa", "sausage", "seafood", "springroll", "stir fry", "tempura", "tortilla"}, Goes: goes{
		"play": {"sort", "whack", "grow", "catch"}, "pack": {"snack"}, "catch": {"snack/cookie", "garden/carrot", "more/apple"},
		"dodge": {"snack/pepper", "more/fire"}, "hero": {"snack/hamster", "more/cat"}, "meet": {"snack/hamster", "more/cat"},
		"trail": {"sweets", "meadow"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "sticker"}}},
	{ID: "food", Handy: true, Broad: true, Words: []string{"food", "snack", "meal", "tableware", "plate", "restaurant", "bowl", "cookware", "utensil", "condiment"}, Goes: goes{
		"play": {"sort", "catch", "whack"}, "pack": {"snack"}, "catch": {"snack/cookie", "more/apple", "garden/carrot"},
		"dodge": {"snack/pepper", "more/bee"}, "hero": {"snack/hamster", "more/cat"}, "meet": {"snack/hamster", "more/cat"},
		"trail": {"sweets", "meadow"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "sticker"}}},
	{ID: "drink", Handy: true, Words: []string{"coffee", "tea", "tea drink", "juice", "milkshake", "smoothie", "lemonade", "cocoa", "cup", "mug", "teapot", "drink", "drinking glass", "soda", "juicer", "kettle", "coffee bean"}, Goes: goes{
		"play": {"catch", "wander", "dodge"}, "pack": {"home", "snack", "snow"}, "catch": {"snack/cookie", "snack/cupcake"},
		"dodge": {"snack/pepper", "more/puddle"}, "hero": {"snack/hamster"}, "meet": {"snack/hamster", "more/cat"},
		"trail": {"sweets", "snowfield"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "drawn"}}},

	// Places.
	{ID: "beach", Place: "at the beach", Words: []string{"beach", "shore", "sand", "sandcastle", "coast", "seaside", "palm tree", "sunbathing", "surfing", "surfboard", "windsurfing", "bodyboard"}, Goes: goes{
		"play": {"quest", "catch", "wander"}, "pack": {"beach", "ocean"}, "catch": {"ocean/shell", "ocean/starfish", "more/ball"},
		"dodge": {"more/crab", "ocean/jellyfish"}, "hero": {"more/explorer", "ocean/turtle"}, "meet": {"ocean/turtle", "more/octopus"},
		"trail": {"ship", "reef", "castle"}, "surprise": {"golden"}, "style": {"drawn", "sticker"}}},
	{ID: "water", Place: "by the water", Words: []string{"ocean", "sea", "lake", "river", "waterfall", "underwater", "water body", "pool", "swimming", "coral reef", "creek", "pond", "island", "harbor", "dock", "water", "waterways", "pier", "harbour", "wetland", "fountain", "snorkeling", "scuba", "swimsuit"}, Goes: goes{
		"play": {"quest", "grow", "dodge"}, "pack": {"ocean", "beach"}, "catch": {"more/fish", "ocean/shell", "more/pearl"},
		"dodge": {"ocean/jellyfish", "more/crab"}, "hero": {"more/explorer", "ocean/turtle"}, "meet": {"more/octopus", "more/seahorse"},
		"trail": {"ship", "reef", "kelp", "grotto"}, "surprise": {"golden"}, "style": {"drawn", "cozy"}}},
	{ID: "mountain", Place: "in the mountains", Words: []string{"mountain", "hill", "cliff", "canyon", "volcano", "rocks", "hiking", "glacier", "cave", "valley"}, Goes: goes{
		"play": {"quest", "run", "wander"}, "pack": {"forest", "snow", "garden"}, "catch": {"more/gem", "more/flower", "more/leaf"},
		"dodge": {"more/bolt", "space/asteroid", "garden/cloud"}, "hero": {"more/explorer", "more/bear"}, "meet": {"more/bear", "garden/bunny"},
		"trail": {"meadow", "hollow", "snowfield"}, "surprise": {"golden"}, "style": {"drawn", "cozy"}}},
	{ID: "forest", Place: "in the forest", Words: []string{"forest", "tree", "woodland", "jungle", "foliage", "branch", "evergreen", "autumn", "path", "trail", "shrub", "vegetation", "ferns", "willow", "sequoia", "moss", "acorn", "mangrove"}, Goes: goes{
		"play": {"wander", "quest", "run"}, "pack": {"forest", "garden", "spooky"}, "catch": {"more/leaf", "garden/strawberry", "more/apple"},
		"dodge": {"more/spider", "more/bee"}, "hero": {"more/explorer", "more/bear"}, "meet": {"more/bear", "more/frog"},
		"trail": {"hollow", "meadow"}, "surprise": {"golden"}, "style": {"cozy", "drawn"}}},
	{ID: "garden", Place: "in the garden", Words: []string{"garden", "grass", "park", "field", "meadow", "farm", "orchard", "vineyard", "greenhouse", "backyard", "lawn", "picnic", "agriculture", "birdhouse", "gazebo", "patio", "watering can", "wheelbarrow", "fence", "hammock", "golf course", "beehive", "barn"}, Goes: goes{
		"play": {"dodge", "wander", "pop"}, "pack": {"garden"}, "catch": {"more/flower", "garden/strawberry", "garden/carrot"},
		"dodge": {"garden/cloud", "more/bee"}, "hero": {"garden/bunny", "more/explorer"}, "meet": {"garden/bunny", "more/frog"},
		"trail": {"meadow", "hollow"}, "surprise": {"golden"}, "style": {"drawn", "cozy"}}},
	{ID: "playground", Place: "at the playground", Words: []string{"playground", "swing", "seesaw", "slide toy", "trampoline", "amusement park", "carousel", "ferris wheel", "rollercoaster", "carnival", "circus", "fairground", "skatepark"}, Goes: goes{
		"play": {"run", "pop", "catch"}, "pack": {"city", "garden"}, "catch": {"more/balloon", "more/ball", "spooky/candy"},
		"dodge": {"more/puddle", "more/sock"}, "hero": {"more/explorer", "more/dog"}, "meet": {"more/dog", "more/robot"},
		"trail": {"meadow", "sweets"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"sticker", "neon"}}},
	{ID: "city", Place: "in the city", Words: []string{"city", "cityscape", "street", "road", "building", "skyscraper", "tower", "crosswalk", "sidewalk", "traffic light", "downtown", "town", "bridge", "alley", "apartment", "domicile", "house", "house single", "roof", "storefront", "arch", "dome", "belltower", "lamppost", "street sign", "parking lot", "stadium"}, Goes: goes{
		"play": {"run", "dodge", "quest"}, "pack": {"city", "garden", "space"}, "catch": {"more/coin", "space/star", "more/balloon"},
		"dodge": {"more/cone", "more/puddle"}, "hero": {"more/explorer", "more/dog"}, "meet": {"more/robot", "more/dog"},
		"trail": {"castle", "meadow", "moon"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"pixel", "neon"}}},
	{ID: "snow", Place: "in the snow", Words: []string{"snow", "snowman", "ice", "blizzard", "skiing", "snowboarding", "sledding", "ice skating", "igloo", "iceberg", "winter", "winter sport", "sled", "ski", "snowball", "snowboard", "snowmobile", "snowshoe", "ice skates", "ski equipment", "chairlift"}, Goes: goes{
		"play": {"run", "dodge", "quest"}, "pack": {"snow"}, "catch": {"snow/snowflake", "snow/mitten"},
		"dodge": {"snow/icicle", "more/puddle"}, "hero": {"more/penguin", "snow/cub"}, "meet": {"more/penguin", "snow/cub"},
		"trail": {"snowfield", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"drawn", "sticker"}}},
	{ID: "desert", Place: "in the desert", Words: []string{"desert", "dunes", "cactus", "pyramid"}, Goes: goes{
		"play": {"quest", "run", "dodge"}, "pack": {"beach", "space", "garden"}, "catch": {"more/gem", "more/coin"},
		"dodge": {"more/spider", "more/fire"}, "hero": {"more/explorer", "more/dino"}, "meet": {"more/dino", "more/robot"},
		"trail": {"meadow", "castle", "moon"}, "surprise": {"golden"}, "style": {"drawn", "pixel"}}},
	{ID: "night", Place: "under the stars", Words: []string{"night sky", "moon", "stars", "aurora", "fireworks", "galaxy", "planet", "telescope", "celestial body", "sparkler", "night"}, Goes: goes{
		"play": {"pop", "dodge", "wander"}, "pack": {"space", "city", "spooky"}, "catch": {"space/star", "space/planet"},
		"dodge": {"space/asteroid", "spooky/bat"}, "hero": {"space/rocket", "more/robot"}, "meet": {"space/rocket", "more/robot"},
		"trail": {"moon", "hollow"}, "surprise": {"golden"}, "style": {"neon", "drawn"}}},
	{ID: "sky", Broad: true, Place: "up in the sky", Words: []string{"sunset", "sunrise", "sunset sunrise", "sky", "blue sky", "clouds", "rainbow", "sun"}, Goes: goes{
		"play": {"wander", "catch", "dodge"}, "pack": {"garden", "beach", "space"}, "catch": {"more/balloon", "space/star"},
		"dodge": {"garden/cloud", "more/bolt"}, "hero": {"more/explorer", "more/dragon"}, "meet": {"more/unicorn", "more/dragon"},
		"trail": {"meadow", "moon"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"drawn", "cozy"}}},
	{ID: "castle", Place: "at the castle", Words: []string{"castle", "ruins", "palace", "fort", "monument", "statue", "obelisk", "megalith", "gargoyle"}, Goes: goes{
		"play": {"quest", "dodge", "run"}, "pack": {"spooky", "forest", "garden"}, "catch": {"more/gem", "more/coin"},
		"dodge": {"more/fire", "spooky/bat", "more/monster"}, "hero": {"more/explorer", "more/dragon"}, "meet": {"more/dragon", "more/unicorn"},
		"trail": {"castle", "hollow", "meadow"}, "surprise": {"heart"}, "style": {"pixel", "drawn"}}},
	{ID: "room", Place: "at home", Words: []string{"living room", "bedroom", "kitchen", "kitchen room", "room", "interior room", "sofa", "bed", "bedding", "furniture", "bookshelf", "bathtub", "bathroom", "dining room", "pillow", "blanket", "chair", "chair other", "armchair", "table", "desk", "lamp", "cabinet", "curtain", "stool", "stairs", "fireplace", "refrigerator", "clock", "appliance"}, Goes: goes{
		"play": {"sort", "dodge", "whack"}, "pack": {"home", "snack", "spooky"}, "catch": {"snack/cookie", "more/yarn", "more/ball"},
		"dodge": {"more/sock", "more/vacuum"}, "hero": {"more/cat", "snack/hamster"}, "meet": {"more/cat", "more/dog"},
		"trail": {"sweets", "meadow"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "sticker"}}},

	// Things.
	{ID: "flower", Handy: true, Words: []string{"flower", "rose", "tulip", "sunflower", "daisy", "blossom", "bouquet", "orchid", "plant", "daffodil", "decorative plant", "dandelion", "poppy", "lily", "begonia", "carnation", "chrysanthemum", "cornflower", "dahlia", "flower arrangement", "holly", "ivy", "marigold", "petunia", "poinsettia", "snapdragon", "vase", "bonsai"}, Goes: goes{
		"play": {"pop", "catch", "wander"}, "pack": {"garden", "forest"}, "catch": {"more/flower", "more/leaf"},
		"dodge": {"garden/cloud", "more/bee"}, "hero": {"garden/bunny", "more/frog"}, "meet": {"garden/bunny", "more/frog"},
		"trail": {"meadow", "hollow"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"drawn", "cozy"}}},
	{ID: "car", Handy: true, Words: []string{"car", "automobile", "truck", "taxi", "van", "bus", "suv", "jeep", "convertible", "firetruck", "ambulance", "tractor", "bulldozer", "motorsport", "vehicle", "formula one car", "go kart", "limousine", "engine vehicle", "sportscar", "grand prix", "nascar", "motorhome", "backhoe", "forklift", "tire", "garage"}, Goes: goes{
		"play": {"run", "dodge", "survive"}, "pack": {"city", "garden", "snow"}, "catch": {"more/coin", "space/star"},
		"dodge": {"more/cone", "more/puddle"}, "hero": {"more/car"}, "meet": {"more/robot", "more/car"},
		"trail": {"meadow", "snowfield", "moon"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"pixel", "neon"}}},
	{ID: "bike", Handy: true, Words: []string{"bicycle", "bike", "motorcycle", "scooter", "skateboard", "skateboarding", "rollerskates", "tricycle", "moped", "cycling", "motocross", "rollerskating"}, Goes: goes{
		"play": {"run", "dodge", "survive"}, "pack": {"city", "forest", "garden"}, "catch": {"more/coin", "more/heart"},
		"dodge": {"more/cone", "more/puddle"}, "hero": {"more/explorer", "more/dog"}, "meet": {"more/dog", "more/robot"},
		"trail": {"meadow", "hollow"}, "surprise": {"heart"}, "progress": {"path"}, "style": {"pixel", "sticker"}}},
	{ID: "train", Handy: true, Words: []string{"train", "locomotive", "streetcar", "tram", "railroad", "train toy", "train real", "track rail"}, Goes: goes{
		"play": {"run", "sort", "quest"}, "pack": {"city", "forest", "snow"}, "catch": {"more/coin", "more/apple"},
		"dodge": {"more/cone", "garden/cloud"}, "hero": {"more/car", "more/bear"}, "meet": {"more/bear", "more/dog"},
		"trail": {"meadow", "hollow", "snowfield"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"pixel", "drawn"}}},
	{ID: "aircraft", Handy: true, Words: []string{"airplane", "aircraft", "helicopter", "balloon hotair", "hot air balloon", "kite", "parachute", "drone", "drone machine", "glider", "airshow", "airport", "hangglider", "propeller"}, Goes: goes{
		"play": {"dodge", "survive", "catch"}, "pack": {"city", "garden", "space"}, "catch": {"space/star", "more/balloon"},
		"dodge": {"garden/cloud", "more/bolt"}, "hero": {"space/rocket", "more/dragon"}, "meet": {"space/rocket", "more/dragon"},
		"trail": {"meadow", "moon"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"drawn", "pixel"}}},
	{ID: "rocket", Handy: true, Words: []string{"rocket", "spaceship", "astronaut", "satellite", "ufo", "alien"}, Goes: goes{
		"play": {"dodge", "survive", "quest"}, "pack": {"space"}, "catch": {"space/star", "space/planet"},
		"dodge": {"space/asteroid", "more/bolt"}, "hero": {"space/rocket"}, "meet": {"more/robot", "space/rocket"},
		"trail": {"moon", "meadow"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"neon", "pixel"}}},
	{ID: "boat", Handy: true, Words: []string{"boat", "ship", "sailboat", "canoe", "kayak", "rowboat", "speedboat", "watercraft", "submarine", "submarine water", "cruise ship", "houseboat", "barge", "yacht", "warship", "jetski", "oar"}, Goes: goes{
		"play": {"quest", "dodge", "run"}, "pack": {"ocean"}, "catch": {"more/fish", "ocean/shell", "more/pearl"},
		"dodge": {"ocean/jellyfish", "more/bolt"}, "hero": {"more/explorer", "ocean/turtle"}, "meet": {"more/octopus", "ocean/turtle"},
		"trail": {"ship", "reef", "castle"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"drawn", "sticker"}}},
	{ID: "ball", Handy: true, Words: []string{"ball", "soccer", "football", "basketball", "baseball", "tennis", "volleyball", "golf ball", "golf", "bowling", "ballgames", "sport", "sports equipment", "frisbee", "rugby", "athletics", "badminton", "baseball bat", "golf club", "hockey", "ping pong", "polo", "racquet", "scoreboard", "waterpolo"}, Goes: goes{
		"play": {"catch", "pop", "dodge"}, "pack": {"garden", "beach", "city"}, "catch": {"more/ball", "more/coin"},
		"dodge": {"more/puddle", "more/sock"}, "hero": {"more/dog", "more/bear"}, "meet": {"more/dog", "more/cat"},
		"trail": {"meadow", "snowfield"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"sticker", "pixel"}}},
	{ID: "toy", Handy: true, Words: []string{"toy", "teddy bear", "teddy", "doll", "figurine", "puppet", "blocks", "building blocks", "jigsaw", "puzzles", "board game", "piggybank", "domino", "dice", "play card", "chess"}, Goes: goes{
		"play": {"sort", "dodge", "quest"}, "pack": {"home", "snack", "garden"}, "catch": {"more/ball", "more/balloon", "more/heart"},
		"dodge": {"more/sock", "more/vacuum"}, "hero": {"more/bear", "more/robot"}, "meet": {"more/bear", "more/robot"},
		"trail": {"sweets", "meadow", "castle"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"cozy", "sticker"}}},
	{ID: "robot", Handy: true, Words: []string{"robot", "computer", "laptop", "circuit board", "gamepad", "joystick", "consumer electronics", "television", "arcade", "calculator", "phone", "printer", "computer keyboard", "computer monitor", "gears", "videogame", "microwave"}, Goes: goes{
		"play": {"dodge", "survive", "sort"}, "pack": {"space", "city", "home"}, "catch": {"more/gem", "more/coin", "space/star"},
		"dodge": {"more/bolt", "space/asteroid"}, "hero": {"more/robot"}, "meet": {"more/robot", "space/rocket"},
		"trail": {"moon", "castle"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"pixel", "neon"}}},
	{ID: "music", Handy: true, Words: []string{"guitar", "piano", "drum", "violin", "trumpet", "saxophone", "flute", "microphone", "ukulele", "concert", "music", "accordion", "cello", "harp", "orchestra", "headphones", "speakers music", "musical instrument", "string instrument", "organ instrument", "woodwind", "clarinet", "trombone", "tuba", "xylophone", "tambourine", "karaoke", "singer", "ballet", "dancing", "stereo"}, Goes: goes{
		"play": {"pop", "catch", "run"}, "pack": {"home", "space", "spooky"}, "catch": {"more/note", "space/star"},
		"dodge": {"more/bolt", "more/sock"}, "hero": {"more/robot", "more/cat"}, "meet": {"more/robot", "more/cat"},
		"trail": {"moon", "castle"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"neon", "sticker"}}},
	{ID: "book", Handy: true, Words: []string{"book", "library", "magazine", "newspaper", "comic", "printed page", "map", "typewriter"}, Goes: goes{
		"play": {"quest", "wander", "sort"}, "pack": {"home", "spooky", "space"}, "catch": {"more/gem", "space/star", "more/crayon"},
		"dodge": {"more/monster", "more/puddle"}, "hero": {"more/dragon", "more/explorer"}, "meet": {"more/dragon", "more/robot"},
		"trail": {"castle", "hollow", "moon"}, "surprise": {"golden"}, "style": {"cozy", "drawn"}}},
	{ID: "clothes", Handy: true, Words: []string{"shoe", "sneaker", "boot", "footwear", "hat", "sunglasses", "backpack", "bag", "clothing", "jacket", "dress", "sweater", "scarf", "glove", "umbrella", "headgear", "helmet", "jeans", "kimono", "gown", "suit", "purse", "necktie", "beanie", "fedora", "sunhat", "sock", "sandal", "high heel", "mitten", "eyeglasses", "luggage"}, Goes: goes{
		"play": {"sort", "dodge", "whack"}, "pack": {"home", "snow", "garden"}, "catch": {"snow/mitten", "more/heart"},
		"dodge": {"more/sock", "more/puddle"}, "hero": {"more/penguin", "more/bear"}, "meet": {"more/penguin", "more/bear"},
		"trail": {"snowfield", "meadow"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"sticker", "cozy"}}},
	{ID: "treasure", Handy: true, Words: []string{"jewelry", "gemstone", "ring", "necklace", "coin", "medal", "trophy", "crown", "treasure", "seashell", "shell", "tiara", "money"}, Goes: goes{
		"play": {"catch", "quest", "run"}, "pack": {"ocean", "beach", "spooky"}, "catch": {"more/gem", "more/coin", "more/pearl"},
		"dodge": {"more/crab", "more/monster"}, "hero": {"more/explorer", "more/dragon"}, "meet": {"more/octopus", "more/dragon"},
		"trail": {"ship", "grotto", "castle"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"drawn", "neon"}}},

	// Days out and drawings.
	{ID: "party", Words: []string{"balloon", "party", "birthday", "confetti", "celebration", "decoration", "disco ball", "present", "gift", "ceremony", "parade", "firecracker", "clown", "wedding"}, Goes: goes{
		"play": {"pop", "catch", "sort"}, "pack": {"home", "snack", "space"}, "catch": {"more/balloon", "snack/cupcake", "spooky/candy"},
		"dodge": {"more/sock", "snack/pepper"}, "hero": {"more/unicorn", "more/bear"}, "meet": {"more/unicorn", "more/bear"},
		"trail": {"sweets", "castle"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"sticker", "neon"}}},
	{ID: "decorations", Words: []string{"christmas tree", "christmas", "christmas decoration", "santa claus", "candy cane", "wreath", "ornament", "mistletoe", "reindeer", "lantern", "candle"}, Goes: goes{
		"play": {"catch", "run", "sort"}, "pack": {"snow", "snack"}, "catch": {"snow/snowflake", "spooky/candy", "snow/mitten"},
		"dodge": {"snow/icicle", "more/sock"}, "hero": {"snow/cub", "more/penguin"}, "meet": {"more/penguin", "more/bear"},
		"trail": {"snowfield", "sweets"}, "surprise": {"golden"}, "progress": {"path"}, "style": {"cozy", "sticker"}}},
	{ID: "halloween", Words: []string{"halloween", "jack o lantern", "pumpkin", "skeleton", "costume", "ghost", "witch", "scarecrow", "skull", "spiderweb", "mask"}, Goes: goes{
		"play": {"whack", "dodge", "quest"}, "pack": {"spooky"}, "catch": {"spooky/candy", "spooky/pumpkin"},
		"dodge": {"spooky/bat", "more/spider"}, "hero": {"spooky/ghost", "more/dragon"}, "meet": {"spooky/ghost", "more/cat"},
		"trail": {"hollow", "castle"}, "surprise": {"heart"}, "style": {"neon", "sticker"}}},
	{ID: "drawing", Words: []string{"illustrations", "illustration", "drawing", "sketch", "painting", "doodle", "crayon", "handwriting", "easel", "paintbrush", "art", "origami", "cartoon"}, Goes: goes{
		"play": {"dodge", "quest", "pop"}, "pack": {"space", "garden", "home"}, "catch": {"more/crayon", "space/star", "more/heart"},
		"dodge": {"more/eraser", "more/puddle"}, "hero": {"more/robot", "more/dragon"}, "meet": {"more/robot", "more/dragon"},
		"trail": {"meadow", "castle", "moon"}, "surprise": {"golden"}, "progress": {"rainbow"}, "style": {"drawn", "sticker"}}},
}

// Subjects returns everything a picture can show, in the order a client
// tries them.
func Subjects() []Subject { return subjects }

// Line is how a way to play is put in words around a creator's own cast.
// {hero} {catch} and {dodge} are who and what is in it, {place} is where
// ("in the garden", or nothing), and a slot with a capital is for a title,
// where {Thing} is one of what is caught and {Spot} the place in one of their
// own pictures ("Tower").
type Line struct {
	Pitch string
	// Titles name the game. A client uses one whose slots it can fill, so
	// every way to play has one with no {Hero}.
	Titles []string
}

var lines = map[string]Line{
	"dodge": {"{hero} catches {catch} and dodges {dodge} {place}.",
		[]string{"{Hero} and the Falling {Catch}", "{Hero} {Place}", "Catch It, {Hero}!", "{Catch}, Not {Dodge}!", "{Hero} at the {Spot}"}},
	"catch": {"{hero} catches {catch} {place}. Nobody can lose.",
		[]string{"It's Raining {Catch}", "{Hero} Catches Them All", "{Hero} {Place}", "Busy Day at the {Spot}"}},
	"survive": {"{hero} dodges {dodge} {place} until time runs out.",
		[]string{"{Hero} Against the {Dodge}", "Hold On, {Hero}!", "Look Out for the {Dodge}!", "Trouble at the {Spot}"}},
	"pop": {"Tap {catch} with {hero} {place} before they drift away.",
		[]string{"{Hero}'s Tap Party", "Tap Tap {Thing}", "{Hero} {Place}"}},
	"whack": {"Help {hero} tap {catch}, but never {dodge}.",
		[]string{"{Catch}, Not {Dodge}", "Hands Off the {Dodge}", "{Hero} Says {Catch} Only"}},
	"quest": {"{hero} sets off on an adventure {place}, finds {catch} and helps friends on the way.",
		[]string{"{Hero}'s Big Adventure", "{Hero} and the Lost {Catch}", "The Search for {Catch}", "The Way Back to the {Spot}"}},
	"wander": {"{hero} takes a gentle walk {place}, finds {catch} and helps friends.",
		[]string{"{Hero} Goes for a Walk", "{Hero} {Place}", "The Quiet Search for {Catch}", "A Walk to the {Spot}"}},
	"run": {"{hero} runs down three lanes {place}, grabs {catch} and misses {dodge}.",
		[]string{"Run, {Hero}, Run!", "{Hero} on the Loose", "The Big {Thing} Dash", "The Big {Spot} Run"}},
	"grow": {"{hero} eats {catch} {place} and grows until nothing is too big.",
		[]string{"The Biggest {Hero}", "{Hero} Is Still Hungry", "One More {Thing}"}},
	"sort": {"{hero} sorts {catch} into baskets, with one just for {dodge}.",
		[]string{"{Hero} Tidies Up", "The Great {Thing} Mix-Up", "{Hero} and the Big Mess"}},
}

// LineFor returns the words for a way to play.
func LineFor(play string) Line { return lines[play] }

// Many is what several of a ready-made thing are called.
func Many(ref string) string {
	if c, ok := byRef[ref]; ok {
		return recipe.Plural(c.Name)
	}
	return ""
}

// own says an answer around the creator's own hero, {hero}.
var own = map[string]string{
	"easy": "Slow, and {hero} has five lives.", "normal": "A steady pace, and {hero} has three lives.", "tricky": "Fast, and {hero} has only two lives.",
	"golden": "A golden star swoops in for {hero}, worth 5 points.", "heart": "A heart drops in and gives {hero} a life back.",
	"none": "Just {hero} and the game.", "rainbow": "{hero} colors in a rainbow, band by band.", "path": "{hero} runs to the door, step by step.",
}

// Own is an answer's line with {hero} where the creator's own hero goes,
// or "" when it has none.
func Own(question, answer string) string {
	switch question {
	case "level", "surprise", "progress":
		return own[answer]
	}
	return ""
}

// place finishes "It happens …" for each world.
var place = map[string]string{
	"space": "in space", "ocean": "under the sea", "garden": "in the garden", "snack": "in Snack Land",
	"spooky": "on a spooky night", "snow": "in the snow",
	"forest": "in the forest", "beach": "at the beach", "city": "in the city", "home": "at home",
}

// PlaceOf is where a world is, in words.
func PlaceOf(pack string) string { return place[pack] }

// Voice is a world's own words, for a game made from a creator's pictures
// that comes with no story.
func Voice(pick Pick) creative.Voice {
	p, ok := LookupPack(pick.Pack)
	if !ok {
		return creative.Voice{}
	}
	return creative.Voice(p.Words)
}
