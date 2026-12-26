package whatsapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Signed tells whether the service sent a body: it signs each one with the secret of the app.
func Signed(secret, header string, body []byte) bool {
	sent, err := hex.DecodeString(strings.TrimPrefix(header, "sha256="))
	if secret == "" || err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)

	return hmac.Equal(sent, mac.Sum(nil))
}

// Person is who wrote or got a message. Either of the two may be missing, because people can hide their numbers.
type Person struct{ Phone, User string }

// News is one thing that the service told.
type News struct {
	Number string // the id of the one that it happened at
	Person Person
	At     time.Time
	// Stop and Return are what the person asked for.
	Stop, Return bool
	// Message is the one that Status is about, or the one that the person answered.
	Message string
	Status  string // sent, delivered, read or failed
	Code    int    // of a message that failed
}

// Read gives what matters here in a body, in the order that it came. What it does not know is left out.
func Read(body []byte) ([]News, error) {
	var told struct {
		Entry []struct {
			Changes []struct {
				Value struct {
					Metadata struct {
						Number string `json:"phone_number_id"`
					} `json:"metadata"`
					Messages []struct {
						From string `json:"from"`
						User string `json:"from_user_id"`
						At   string `json:"timestamp"`
						Text struct {
							Body string `json:"body"`
						} `json:"text"`
						Button struct {
							Text string `json:"text"`
						} `json:"button"`
						Context struct {
							ID string `json:"id"`
						} `json:"context"`
					} `json:"messages"`
					Statuses []struct {
						ID     string `json:"id"`
						Status string `json:"status"`
						At     string `json:"timestamp"`
						Phone  string `json:"recipient_id"`
						User   string `json:"recipient_user_id"`
						Errors []struct {
							Code int `json:"code"`
						} `json:"errors"`
					} `json:"statuses"`
					Preferences []struct {
						Phone string `json:"wa_id"`
						User  string `json:"user_id"`
						Value string `json:"value"`
						At    int64  `json:"timestamp"`
					} `json:"user_preferences"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &told); err != nil {
		return nil, err
	}
	var news []News
	for _, entry := range told.Entry {
		for _, change := range entry.Changes {
			at := change.Value.Metadata.Number
			for _, m := range change.Value.Messages {
				one := News{Number: at, Person: Person{m.From, m.User}, At: moment(m.At), Message: m.Context.ID}
				said := m.Text.Body + m.Button.Text // there is only one of the two
				if one.Stop, one.Return = Stops(said), Returns(said); one.Stop || one.Return {
					news = append(news, one)
				}
			}
			for _, p := range change.Value.Preferences {
				one := News{Number: at, Person: Person{p.Phone, p.User}, At: time.Unix(p.At, 0), Stop: p.Value == "stop", Return: p.Value == "resume"}
				if one.Stop || one.Return {
					news = append(news, one)
				}
			}
			for _, s := range change.Value.Statuses {
				one := News{Number: at, Person: Person{s.Phone, s.User}, At: moment(s.At), Message: s.ID, Status: s.Status}
				if len(s.Errors) > 0 {
					one.Code = s.Errors[0].Code
				}
				one.Stop = KindOf(one.Code) == Stopped
				news = append(news, one)
			}
		}
	}

	return news, nil
}

func moment(seconds string) time.Time {
	n, _ := strconv.ParseInt(seconds, 10, 64)

	return time.Unix(n, 0)
}

// The words are of the languages of the studio, without accents.
var (
	stopWords = []string{
		"sair", "parar", "pare", "cancelar", "descadastrar", "remover", "stop", "unsubscribe", "quit", "end", "cancel", "optout", "opt out",
		"salir", "baja", "detener", "desuscribir", "arret", "arreter", "stopp", "abbestellen",
	}
	returnWords = []string{"voltar", "start", "volver", "resume", "retomar", "reprendre"}
	// polite are the words that people put around them.
	polite = []string{"quero", "por", "favor", "please", "quiero", "me", "da", "de", "la", "lista", "desta", "list", "as", "mensagens", "mensajes", "messages", "the", "enviar", "receber", "obrigado", "obrigada", "gracias", "thanks", "thank", "you"}
)

// Stops tells whether an answer asks for no more messages. It is one of the words, alone or with the ones
// that people put around it: "a loja vai cancelar o pedido?" asks for nothing.
func Stops(text string) bool { return asks(text, stopWords) }

// Returns tells whether an answer asks for the messages again.
func Returns(text string) bool { return asks(text, returnWords) }

func asks(text string, wanted []string) bool {
	words := plainWords(text)
	if slices.Contains(wanted, strings.Join(words, " ")) {
		return true
	}
	found := false
	for _, word := range words {
		if slices.Contains(wanted, word) {
			found = true
		} else if !slices.Contains(polite, word) {
			return false
		}
	}

	return found
}

// tellsHowToStop looks for one of the words in a text of the template.
func tellsHowToStop(text string) bool {
	return slices.ContainsFunc(plainWords(text), func(word string) bool { return slices.Contains(stopWords, word) })
}

func plainWords(text string) []string {
	plain, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(text))
	if err != nil {
		plain = strings.ToLower(text)
	}

	return strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// Same writes a number as every way to write it: with only its digits, and without the ones that the
// numbers of mobile phones have in one way and not in the other in Brazil, Argentina and Mexico.
func Same(phone string) string {
	digits := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}

		return r
	}, phone)
	switch {
	case strings.HasPrefix(digits, "55") && len(digits) == 13 && digits[4] == '9':
		return digits[:4] + digits[5:]
	case strings.HasPrefix(digits, "549") && len(digits) == 13, strings.HasPrefix(digits, "521") && len(digits) == 13:
		return digits[:2] + digits[3:]
	}

	return digits
}
