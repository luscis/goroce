package model

// Bond describes one explicitly managed Linux master and its physical ports.
// Remove is an explicit target. Omitting a bond never requests a deletion.
type Bond struct {
	Name, Mode          string
	Members             []string
	Hash, Rate, Primary string
	MIIMon              int
	UpDelay             int `json:",omitempty"`
	DownDelay           int `json:",omitempty"`
	Remove              bool
}

type BondState struct {
	Bond  Bond
	Links []Network
}
