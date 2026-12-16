package pii

func init() {
	registerRegex(TypeEmail,
		`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}\b`,
		nil,
	)
}
