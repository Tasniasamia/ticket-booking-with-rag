"use client";

import { useEffect, useRef, useState, useTransition } from "react";
import { Bot, MessageCircle, Send, X, Loader2, ExternalLink } from "lucide-react";
import { chatRagAction, getRagStatusAction } from "@/features/rag/actions";
import type { ChatMessage, RagChatHistoryMessage } from "@/features/rag/types";

function uid() {
  return `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

export function RagChatWidget() {
  const [open, setOpen] = useState(false);
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [input, setInput] = useState("");
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [pending, startTransition] = useTransition();
  const bottomRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let alive = true;
    getRagStatusAction().then((res) => {
      if (!alive) return;
      setEnabled(Boolean(res.success && res.status?.enabled));
    });
    return () => {
      alive = false;
    };
  }, []);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages, open]);

  if (enabled === false) return null;

  const send = () => {
    const question = input.trim();
    if (!question || pending) return;

    const userMsg: ChatMessage = { id: uid(), role: "user", content: question };
    setMessages((prev) => [...prev, userMsg]);
    setInput("");

    const history: RagChatHistoryMessage[] = [...messages, userMsg]
      .slice(-6)
      .map((m) => ({ role: m.role, content: m.content }));

    startTransition(async () => {
      const res = await chatRagAction({ question, history });
      if (!res.success || !res.data) {
        setMessages((prev) => [
          ...prev,
          {
            id: uid(),
            role: "assistant",
            content: res.message ?? "Sorry, I could not answer right now.",
            grounded: false,
          },
        ]);
        return;
      }
      setMessages((prev) => [
        ...prev,
        {
          id: uid(),
          role: "assistant",
          content: res.data!.answer,
          citations: res.data!.citations,
          grounded: res.data!.grounded,
        },
      ]);
    });
  };

  return (
    <>
      {/* Floating toggle */}
      <button
        type="button"
        aria-label={open ? "Close assistant" : "Open assistant"}
        onClick={() => setOpen((v) => !v)}
        className="fixed bottom-5 right-5 z-50 flex size-14 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-lg transition hover:scale-105 hover:bg-primary/90"
      >
        {open ? <X className="size-6" /> : <MessageCircle className="size-6" />}
      </button>

      {open && (
        <div className="fixed bottom-24 right-5 z-50 flex h-[min(560px,70vh)] w-[min(400px,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-border bg-bg shadow-2xl">
          <div className="flex items-center gap-2 border-b border-border bg-fg/5 px-4 py-3">
            <div className="flex size-9 items-center justify-center rounded-full bg-primary/15 text-primary">
              <Bot className="size-5" />
            </div>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-semibold">Ticket Assistant</p>
              <p className="truncate text-xs text-fg/60">Ask about events, tickets & FAQs</p>
            </div>
          </div>

          <div className="flex-1 space-y-3 overflow-y-auto px-3 py-3">
            {messages.length === 0 && (
              <div className="rounded-xl bg-fg/5 p-3 text-sm text-fg/70">
                Hi! Ask me things like:
                <ul className="mt-2 list-disc space-y-1 pl-5">
                  <li>What events are available?</li>
                  <li>How do refunds work?</li>
                  <li>Where is the venue?</li>
                </ul>
              </div>
            )}

            {messages.map((m) => (
              <div
                key={m.id}
                className={`flex ${m.role === "user" ? "justify-end" : "justify-start"}`}
              >
                <div
                  className={`max-w-[90%] rounded-2xl px-3 py-2 text-sm leading-relaxed ${
                    m.role === "user"
                      ? "bg-primary text-primary-foreground"
                      : "bg-fg/8 text-fg"
                  }`}
                >
                  <p className="whitespace-pre-wrap">{m.content}</p>
                  {m.citations && m.citations.length > 0 && (
                    <div className="mt-2 space-y-1 border-t border-fg/10 pt-2">
                      <p className="text-[11px] font-medium opacity-70">Sources</p>
                      {m.citations.slice(0, 4).map((c) => (
                        <div key={`${m.id}-${c.index}`} className="text-[11px] opacity-80">
                          [{c.index}] {c.title}
                          {c.source_url ? (
                            <a
                              href={c.source_url}
                              className="ml-1 inline-flex items-center gap-0.5 underline"
                              target="_blank"
                              rel="noreferrer"
                            >
                              link <ExternalLink className="size-2.5" />
                            </a>
                          ) : null}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            ))}

            {pending && (
              <div className="flex items-center gap-2 text-xs text-fg/60">
                <Loader2 className="size-3.5 animate-spin" /> Thinking…
              </div>
            )}
            <div ref={bottomRef} />
          </div>

          <form
            className="flex items-end gap-2 border-t border-border p-3"
            onSubmit={(e) => {
              e.preventDefault();
              send();
            }}
          >
            <textarea
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault();
                  send();
                }
              }}
              rows={1}
              placeholder="Ask a question…"
              className="max-h-28 min-h-10 flex-1 resize-none rounded-xl border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-primary"
              disabled={pending || enabled === null}
            />
            <button
              type="submit"
              disabled={pending || !input.trim() || enabled === null}
              className="flex size-10 items-center justify-center rounded-xl bg-primary text-primary-foreground disabled:opacity-50"
            >
              {pending ? <Loader2 className="size-4 animate-spin" /> : <Send className="size-4" />}
            </button>
          </form>
        </div>
      )}
    </>
  );
}
