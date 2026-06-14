package dogceo

// Image is a single dog image entry.
type Image struct {
	URL   string `kit:"id" json:"url"`
	Breed string `json:"breed"`
}

// Breed is a single dog breed entry.
type Breed struct {
	Name      string   `kit:"id" json:"name"`
	SubBreeds []string `json:"sub_breeds"`
}

// unexported: only used inside dogceo.go for JSON decode

type breedsResponse struct {
	Message map[string][]string `json:"message"`
	Status  string              `json:"status"`
}

type imagesResponse struct {
	Message []string `json:"message"`
	Status  string   `json:"status"`
}

type randomResponse struct {
	Message string `json:"message"`
	Status  string `json:"status"`
}
