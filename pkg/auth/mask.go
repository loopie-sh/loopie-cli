package auth

// MaskSecret hides at least 50% of characters for secrets of length >= 8,
// and returns "******" for secrets shorter than 8 characters.
func MaskSecret(secret string) string {
	l := len(secret)
	if l < 8 {
		return "******"
	}
	maxVisible := l / 2
	prefixLen := 7
	suffixLen := 4
	if prefixLen+suffixLen > maxVisible {
		suffixLen = maxVisible / 2
		if suffixLen < 2 {
			suffixLen = 2
		}
		prefixLen = maxVisible - suffixLen
		if prefixLen < 1 {
			prefixLen = 1
			suffixLen = maxVisible - 1
		}
	}
	return secret[:prefixLen] + "..." + secret[l-suffixLen:]
}
