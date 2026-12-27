package seed

import (
	"fmt"
	"math/rand/v2"
	"time"
)

const (
	userCount = 5000
	day       = 24 * time.Hour
)

type eventType string

const (
	cartAdd  eventType = "cart_add"
	purchase eventType = "purchase"
)

// user is one generated record. Its addresses are written the way people type
// them and are normalized when they are stored.
type user struct {
	id           int64
	firstName    string
	city         string
	phone        string
	smsConsent   bool
	email        string
	emailConsent bool
	events       []event
}

// event happened age before the moment of seeding. With fixed dates, "the last
// 30 days" would select nobody a few weeks from now.
type event struct {
	kind eventType
	age  time.Duration
}

// cases are the situations that random data may miss. All of them are about the
// example brief: in İstanbul, added to the cart in the last 30 days, bought
// nothing in the last 30 days.
func cases() []user {
	matching := []event{{cartAdd, 5 * day}}

	return []user{
		// 1 and 2 share both addresses, both consent: one message per channel.
		{1, "Ayşe", "İstanbul", "+90 500 000 00 01", true, "user1@example.com", true, matching},
		{2, "Ayşe", "İstanbul", "0500 000 00 01", true, "User1@Example.com", true, matching},

		// 3 and 4 share both addresses, 4 lacks consent: no message.
		{3, "Mehmet", "İstanbul", "+90 500 000 00 03", true, "user3@example.com", true, matching},
		{4, "Mehmet", "İstanbul", "0500 000 00 03", false, "User3@Example.com", false, matching},

		// 6 lacks consent and is outside the audience, but still blocks 5.
		{5, "Zeynep", "İstanbul", "+90 500 000 00 05", true, "user5@example.com", true, matching},
		{6, "Zeynep", "Ankara", "0500 000 00 05", false, "User5@Example.com", false, nil},

		// The example of decision 3: the recent purchase keeps 7 out.
		{7, "Emre", "İstanbul", "0500 000 00 07", true, "user7@example.com", true,
			[]event{{purchase, 25 * day}, {cartAdd, 2 * day}}},

		// Without a first name the text needs a fallback.
		{8, "", "İstanbul", "0500 000 00 08", true, "user8@example.com", true, matching},
	}
}

// generate returns the same users on every call. The eval compares rules by the
// users they select, so its results are comparable only on the same data.
func generate() []user {
	rng := rand.New(rand.NewPCG(2026, 12))
	users := cases()
	firstRandom := len(users)

	for len(users) < userCount {
		id := len(users) + 1
		u := user{
			id:           int64(id),
			firstName:    pick(rng, firstNames),
			city:         pick(rng, cities),
			phone:        fmt.Sprintf("0500 %03d %02d %02d", id/10000, id/100%100, id%100),
			smsConsent:   chance(rng, 75),
			email:        fmt.Sprintf("user%d@example.com", id),
			emailConsent: chance(rng, 70),
		}
		if chance(rng, 3) {
			u.firstName = ""
		}

		// The cases above keep their addresses to themselves.
		if earlier := users[firstRandom:]; len(earlier) > 0 && chance(rng, 4) {
			other := pick(rng, earlier)
			switch rng.IntN(3) {
			case 0:
				u.phone = other.phone
			case 1:
				u.email = other.email
			case 2:
				u.phone, u.email = other.phone, other.email
			}
		}

		if chance(rng, 60) {
			u.events = append(u.events, randomEvents(rng, cartAdd, 90)...)
		}
		if chance(rng, 50) {
			u.events = append(u.events, randomEvents(rng, purchase, 180)...)
		}
		users = append(users, u)
	}
	return users
}

// randomEvents returns one to three events from the last maxDays days.
func randomEvents(rng *rand.Rand, kind eventType, maxDays int) []event {
	events := make([]event, 1+rng.IntN(3))
	for i := range events {
		minutes := rng.IntN(maxDays * 24 * 60)
		events[i] = event{kind, time.Duration(minutes) * time.Minute}
	}
	return events
}

func chance(rng *rand.Rand, percent int) bool { return rng.IntN(100) < percent }

func pick[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// A city that appears more often gets more users.
var cities = []string{
	"İstanbul", "İstanbul", "İstanbul", "İstanbul", "İstanbul", "İstanbul",
	"Ankara", "Ankara", "Ankara",
	"İzmir", "İzmir",
	"Bursa", "Antalya", "Adana", "Konya", "Gaziantep", "Kocaeli", "Eskişehir", "Trabzon", "Diyarbakır",
}

var firstNames = []string{
	"Ayşe", "Fatma", "Zeynep", "Elif", "Merve", "Büşra", "Esra", "Selin", "Derya", "Gül",
	"Özlem", "Çiğdem", "İpek", "Işıl", "Şule", "Mehmet", "Mustafa", "Ahmet", "Ali", "Hüseyin",
	"Emre", "Burak", "Can", "Ömer", "Uğur", "Çağrı", "İbrahim", "Onur", "Ece", "Abdurrahman",
}
