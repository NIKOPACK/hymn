import createClient from "openapi-fetch";
import type { components, paths } from "./schema.d.ts";

const resolvedBaseUrl =
  typeof window !== "undefined" && window.location.origin.startsWith("http")
    ? window.location.origin
    : "http://localhost";

export const apiClient = createClient<paths>({
  baseUrl: resolvedBaseUrl,
  credentials: "same-origin",
  fetch: (input: Request) => globalThis.fetch(input),
});

type ApiErrorBody = components["schemas"]["Error"];

function isApiErrorBody(value: unknown): value is ApiErrorBody {
  if (typeof value !== "object" || value === null) {
    return false;
  }
  const candidate = value as Record<string, unknown>;
  return (
    typeof candidate["code"] === "string" &&
    typeof candidate["message"] === "string"
  );
}

export function extractApiErrorMessage(error: unknown, fallback: string): string {
  if (isApiErrorBody(error)) {
    return `${error.code}: ${error.message}`;
  }
  if (error instanceof Error && error.message.length > 0) {
    return error.message;
  }
  return fallback;
}
