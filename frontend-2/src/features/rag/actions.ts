"use server";

import { getToken } from "@/lib/session";
import { getErrorMessage } from "@/features/auth/service";
import {
  chatRagRequest,
  createRagDocumentRequest,
  deleteRagDocumentRequest,
  getRagStatusRequest,
  listRagDocumentsRequest,
  reindexRagDocumentRequest,
  searchRagRequest,
  syncRagRequest,
} from "./service";
import type {
  RagChatHistoryMessage,
  RagChatResponse,
  RagDocument,
  RagRetrievalResponse,
  RagStatus,
  RagSyncResult,
} from "./types";
import type { PaginationMeta } from "@/components/common/table/table-params";

export async function getRagStatusAction(): Promise<{
  success: boolean;
  message?: string;
  status?: RagStatus;
}> {
  try {
    const res = await getRagStatusRequest();
    return { success: true, status: res.data.data };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function chatRagAction(input: {
  question: string;
  language?: string;
  history?: RagChatHistoryMessage[];
}): Promise<{
  success: boolean;
  message?: string;
  data?: RagChatResponse;
}> {
  const question = (input.question ?? "").trim();
  if (!question) return { success: false, message: "Please enter a question." };
  if (question.length > 1000) return { success: false, message: "Question is too long." };
  try {
    const res = await chatRagRequest({
      question,
      language: input.language,
      history: input.history?.slice(-6),
    });
    return { success: true, data: res.data.data };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function getRagDocumentsAction(params: {
  page?: number;
  limit?: number;
  search?: string;
}): Promise<{
  success: boolean;
  message?: string;
  docs?: RagDocument[];
  meta?: PaginationMeta;
}> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  try {
    const res = await listRagDocumentsRequest({
      page: params.page ?? 1,
      limit: params.limit ?? 20,
      ...(params.search ? { search: params.search } : {}),
    });
    const data = res.data.data;
    return {
      success: true,
      docs: data.docs ?? [],
      meta: data as PaginationMeta,
    };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function createRagDocumentAction(input: {
  title: string;
  content: string;
  language?: string;
  source_url?: string;
}): Promise<{ success: boolean; message?: string; doc?: RagDocument }> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  const title = (input.title ?? "").trim();
  const content = (input.content ?? "").trim();
  if (!title || !content) return { success: false, message: "Title and content are required." };
  try {
    const res = await createRagDocumentRequest({
      title,
      content,
      language: input.language || "en",
      source_url: input.source_url || undefined,
    });
    return {
      success: true,
      message: res.data.message ?? "Document indexed.",
      doc: res.data.data,
    };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function deleteRagDocumentAction(id: number): Promise<{
  success: boolean;
  message?: string;
}> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  try {
    const res = await deleteRagDocumentRequest(id);
    return { success: true, message: res.data.message ?? "Document deleted." };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function reindexRagDocumentAction(id: number): Promise<{
  success: boolean;
  message?: string;
  doc?: RagDocument;
}> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  try {
    const res = await reindexRagDocumentRequest(id);
    return {
      success: true,
      message: res.data.message ?? "Document reindexed.",
      doc: res.data.data,
    };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function syncRagAction(): Promise<{
  success: boolean;
  message?: string;
  result?: RagSyncResult;
}> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  try {
    const res = await syncRagRequest();
    return {
      success: true,
      message: res.data.message ?? "Sync completed.",
      result: res.data.data,
    };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}

export async function searchRagAction(input: {
  query: string;
  top_k?: number;
}): Promise<{
  success: boolean;
  message?: string;
  data?: RagRetrievalResponse;
}> {
  if (!(await getToken())) return { success: false, message: "Please log in." };
  const query = (input.query ?? "").trim();
  if (!query) return { success: false, message: "Query is required." };
  try {
    const res = await searchRagRequest({ query, top_k: input.top_k });
    return { success: true, data: res.data.data };
  } catch (err) {
    return { success: false, message: getErrorMessage(err) };
  }
}
