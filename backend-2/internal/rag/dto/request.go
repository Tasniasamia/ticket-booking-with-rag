package dto

type ChatHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Question string               `json:"question"`
	Language string               `json:"language"`
	History  []ChatHistoryMessage `json:"history"`
}

type CreateDocumentRequest struct {
	Title     string `json:"title"`
	Content   string `json:"content"`
	Language  string `json:"language"`
	SourceURL string `json:"source_url"`
}

type RetrievalRequest struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
}
