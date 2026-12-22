export type RagCitation = {
  index: number;
  document_id: number;
  title: string;
  source_type: string;
  source_url: string;
  language: string;
  excerpt: string;
  score: number;
};

export type RagChatHistoryMessage = {
  role: "user" | "assistant";
  content: string;
};

export type RagChatResponse = {
  answer: string;
  citations: RagCitation[];
  grounded: boolean;
  model?: string;
};

export type RagStatus = {
  enabled: boolean;
  configured: boolean;
  vector_store?: string;
  chat_model?: string;
  embedding_model?: string;
  embedding_dimensions?: number;
  document_count: number;
  indexed_documents: number;
  chunk_count: number;
  last_indexed_at?: string | null;
  message?: string;
};

export type RagDocument = {
  id: number;
  title: string;
  source_type: string;
  source_id?: number | null;
  source_url: string;
  language: string;
  status: string;
  error_message?: string;
  chunk_count: number;
  content_hash: string;
  created_at: string;
  updated_at: string;
};

export type RagSyncResult = {
  documents_seen: number;
  created: number;
  updated: number;
  unchanged: number;
  removed: number;
  failed: number;
  errors?: string[];
  duration_ms: number;
};

export type RagRetrievalResponse = {
  results: RagCitation[];
};

export type ChatMessage = {
  id: string;
  role: "user" | "assistant";
  content: string;
  citations?: RagCitation[];
  grounded?: boolean;
};
