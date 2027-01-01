package regeln

// Weitere Codes neben denen in zeit.go.
const (
	CodeBetrug  = "B1" // Betrugsschutz
	CodeHeimweg = "H1" // eine fremde Domain zeigt ins Heimnetz
)

// Betrug steht vor dem Grund, wenn der Betrugsschutz sperrt, Heimweg, wenn
// eine Domain aus dem Internet auf ein Gerät im Heimnetz zeigt.
const (
	Betrug  = "Betrugsschutz: "
	Heimweg = "Heimnetz-Schutz: "
)
