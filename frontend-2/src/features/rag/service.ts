import { api, publicApi } from "@/lib/api-client";
import type { PaginationMeta } from "@/components/common/table/table-params";
import type {
  RagChatHistoryMessage,
  RagChatResponse,
  RagDocument,
  RagRetrievalResponse,
  RagStatus,
  RagSyncResult,
} from "./types";

type ApiSuccess<T> = {
  success: boolean;
  statusCode: number;
  message: string;
  data: T;
};

export type ApiPaginated<T> = { docs: T[] } & PaginationMeta;

export const getRagStatusRequest = () =>
  publicApi.get<ApiSuccess<RagStatus>>("/rag/status");

export const chatRagRequest = (body: {
  question: string;
  language?: string;
  history?: RagChatHistoryMessage[];
}) => publicApi.post<ApiSuccess<RagChatResponse>>("/rag/chat", body);

export const listRagDocumentsRequest = (params: Record<string, string | number> = {}) =>
  api.get<ApiSuccess<ApiPaginated<RagDocument>>>("/rag/admin/documents", { params });

export const createRagDocumentRequest = (data: {
  title: string;
  content: string;
  language?: string;
  source_url?: string;
}) => api.post<ApiSuccess<RagDocument>>("/rag/admin/documents", data);

export const deleteRagDocumentRequest = (id: number) =>
  api.delete<ApiSuccess<unknown>>(`/rag/admin/documents/${id}`);

export const reindexRagDocumentRequest = (id: number) =>
  api.post<ApiSuccess<RagDocument>>(`/rag/admin/documents/${id}/reindex`);

export const syncRagRequest = () =>
  api.post<ApiSuccess<RagSyncResult>>("/rag/admin/sync");

export const searchRagRequest = (body: { query: string; top_k?: number }) =>
  api.post<ApiSuccess<RagRetrievalResponse>>("/rag/admin/search", body);
