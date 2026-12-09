import { ReactNode } from "react";

import { AssistantPage } from "~/api/assistant/schema";
import { NAV_ITEMS, SUB_NAV_ITEMS } from "~/layouts/layout.constants";

// Questions offered on an empty conversation, each answerable with the
// read-only tools, picked for the page on screen.
const SUGGESTIONS = {
  repository: [
    "What was backed up most recently?",
    "Which restore point is the largest?",
    "Which restore points contain PDF files?",
  ],
  directory: [
    "What is in this directory?",
    "Which are the largest files here?",
    "What changed here since the previous restore point?",
  ],
  file: [
    "What is this file about?",
    "How did this file change across restore points?",
    "Which other restore points hold this file?",
  ],
  errors: [
    "What went wrong in this restore point?",
    "Which paths failed, and why?",
    "Did earlier restore points have the same errors?",
  ],
  compare: [
    "What changed between these restore points?",
    "Which files were added or removed?",
    "Summarize the changes by directory.",
  ],
} as const;

export function suggestionsFor(page: AssistantPage): readonly string[] {
  switch (page.name) {
    case "browse":
      return page.file ? SUGGESTIONS.file : SUGGESTIONS.directory;
    case "errors":
      return SUGGESTIONS.errors;
    case "compare":
      return SUGGESTIONS.compare;
    default:
      return SUGGESTIONS.repository;
  }
}

/** Names the page on screen, as the sidebar does. */
export function pageLabelFor(page: AssistantPage, pathname: string): ReactNode {
  if (page.snapshot) {
    return `Restore point ${page.snapshot.slice(0, 8)}`;
  }
  const root = `/${pathname.split("/")[1]}`;
  return (
    [...NAV_ITEMS, ...SUB_NAV_ITEMS].find(({ href }) => href?.to === root)
      ?.label ?? "this page"
  );
}

type Provider = {
  id: string;
  name: string;
  // Who receives what the model reads, unless it runs on this machine.
  recipient?: string;
  env: Record<string, string>;
};

// See plakar-ui(1) for the variables.
export const PROVIDERS: Provider[] = [
  {
    id: "ollama",
    name: "Ollama",
    env: {
      PLAKAR_ASSISTANT_PROVIDER: "ollama",
      PLAKAR_ASSISTANT_MODEL: "<model>",
    },
  },
  {
    id: "lmstudio",
    name: "LM Studio",
    env: {
      PLAKAR_ASSISTANT_PROVIDER: "lmstudio",
      PLAKAR_ASSISTANT_MODEL: "<model>",
    },
  },
  {
    id: "anthropic",
    name: "Anthropic",
    recipient: "Anthropic",
    env: { ANTHROPIC_API_KEY: "<your key>" },
  },
  {
    id: "openai",
    name: "OpenAI",
    recipient: "OpenAI",
    env: {
      OPENAI_API_KEY: "<your key>",
      PLAKAR_ASSISTANT_MODEL: "<model>",
    },
  },
  {
    id: "gemini",
    name: "Gemini",
    recipient: "Google",
    env: {
      GEMINI_API_KEY: "<your key>",
      PLAKAR_ASSISTANT_MODEL: "<model>",
    },
  },
];

export const ASSISTANT_DOC_URL =
  "https://plakar.io/docs/main/references/commands/plakar-ui/";
