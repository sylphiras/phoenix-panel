// Package hashids is a port of the hashids/hashids PHP library that
// Pterodactyl uses to expose database IDs in the Client API.
package hashids

import (
	"math"
	"strings"
)

// DefaultAlphabet is Pterodactyl's HASHIDS_ALPHABET default.
const DefaultAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890"

// Hashids encodes and decodes numbers.
type Hashids struct {
	salt      string
	minLength int
	alphabet  string
	seps      string
	guards    string
}

// New builds an encoder like `new Hashids($salt, $minLength, $alphabet)`.
func New(salt string, minLength int, alphabet string) *Hashids {
	if alphabet == "" {
		alphabet = DefaultAlphabet
	}
	var uniq strings.Builder
	for _, c := range alphabet {
		if !strings.ContainsRune(uniq.String(), c) {
			uniq.WriteRune(c)
		}
	}
	alphabet = uniq.String()
	seps := ""
	for _, c := range "cfhistuCFHISTU" {
		if strings.ContainsRune(alphabet, c) {
			seps += string(c)
			alphabet = strings.ReplaceAll(alphabet, string(c), "")
		}
	}
	seps = shuffle(seps, salt)
	if seps == "" || float64(len(alphabet))/float64(len(seps)) > 3.5 {
		sepsLength := int(math.Ceil(float64(len(alphabet)) / 3.5))
		if sepsLength > len(seps) {
			diff := sepsLength - len(seps)
			seps += alphabet[:diff]
			alphabet = alphabet[diff:]
		}
	}
	alphabet = shuffle(alphabet, salt)
	guardCount := int(math.Ceil(float64(len(alphabet)) / 12))
	var guards string
	if len(alphabet) < 3 {
		guards = seps[:guardCount]
		seps = seps[guardCount:]
	} else {
		guards = alphabet[:guardCount]
		alphabet = alphabet[guardCount:]
	}
	return &Hashids{salt: salt, minLength: minLength, alphabet: alphabet, seps: seps, guards: guards}
}

func shuffle(alphabet, salt string) string {
	if salt == "" || alphabet == "" {
		return alphabet
	}
	a := []byte(alphabet)
	for i, v, p := len(a)-1, 0, 0; i > 0; i, v = i-1, v+1 {
		v %= len(salt)
		n := int(salt[v])
		p += n
		j := (n + v + p) % i
		a[i], a[j] = a[j], a[i]
	}
	return string(a)
}

func hash(input uint64, alphabet string) string {
	n := uint64(len(alphabet))
	out := ""
	for {
		out = string(alphabet[input%n]) + out
		input /= n
		if input == 0 {
			return out
		}
	}
}

func unhash(input, alphabet string) (uint64, bool) {
	var out uint64
	for i := 0; i < len(input); i++ {
		pos := strings.IndexByte(alphabet, input[i])
		if pos < 0 {
			return 0, false
		}
		out = out*uint64(len(alphabet)) + uint64(pos)
	}
	return out, true
}

// Encode encodes the numbers.
func (h *Hashids) Encode(numbers ...uint64) string {
	if len(numbers) == 0 {
		return ""
	}
	alphabet := h.alphabet
	var hashInt uint64
	for i, n := range numbers {
		hashInt += n % uint64(i+100)
	}
	lottery := string(alphabet[hashInt%uint64(len(alphabet))])
	ret := lottery
	for i, n := range numbers {
		buffer := lottery + h.salt + alphabet
		alphabet = shuffle(alphabet, buffer[:len(alphabet)])
		last := hash(n, alphabet)
		ret += last
		if i+1 < len(numbers) {
			n %= uint64(last[0]) + uint64(i)
			ret += string(h.seps[n%uint64(len(h.seps))])
		}
	}
	if len(ret) < h.minLength {
		idx := (hashInt + uint64(ret[0])) % uint64(len(h.guards))
		ret = string(h.guards[idx]) + ret
		if len(ret) < h.minLength {
			idx = (hashInt + uint64(ret[2])) % uint64(len(h.guards))
			ret += string(h.guards[idx])
		}
	}
	half := len(alphabet) / 2
	for len(ret) < h.minLength {
		alphabet = shuffle(alphabet, alphabet)
		ret = alphabet[half:] + ret + alphabet[:half]
		if excess := len(ret) - h.minLength; excess > 0 {
			ret = ret[excess/2 : excess/2+h.minLength]
		}
	}
	return ret
}

// Decode decodes a hash, returning nil when it is not valid.
func (h *Hashids) Decode(s string) []uint64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	alphabet := h.alphabet
	parts := splitAny(s, h.guards)
	i := 0
	if len(parts) == 3 || len(parts) == 2 {
		i = 1
	}
	breakdown := parts[i]
	if breakdown == "" {
		return nil
	}
	lottery := string(breakdown[0])
	var out []uint64
	for _, sub := range splitAny(breakdown[1:], h.seps) {
		buffer := lottery + h.salt + alphabet
		alphabet = shuffle(alphabet, buffer[:len(alphabet)])
		n, ok := unhash(sub, alphabet)
		if !ok {
			return nil
		}
		out = append(out, n)
	}
	if h.Encode(out...) != s {
		return nil
	}
	return out
}

// DecodeFirst returns the first decoded number.
func (h *Hashids) DecodeFirst(s string) (uint64, bool) {
	out := h.Decode(s)
	if len(out) == 0 {
		return 0, false
	}
	return out[0], true
}

func splitAny(s, chars string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(chars, r) })
}
