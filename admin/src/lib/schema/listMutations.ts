import { api, ApiClientError } from '$lib/api/client';
import type { ApiResponse, ContentItem } from '$lib/api/types';

export async function patchInlineCell(
  baseEndpoint: string,
  item: ContentItem,
  fieldKey: string,
  nextValue: unknown,
  formatError: (err: unknown) => string
): Promise<{ data?: ContentItem; error?: string }> {
  try {
    const res = await api.patch<ApiResponse<ContentItem>>(
      `${baseEndpoint}/${encodeURIComponent(String(item.id))}`,
      {
        fields: { [fieldKey]: nextValue },
        version: typeof item.version === 'number' ? item.version : undefined,
      }
    );
    return { data: res?.data };
  } catch (err) {
    return { error: formatError(err) };
  }
}

export function formatApiMutationError(
  err: unknown,
  requestIdLabel: string,
  fallback: string
): string {
  if (err instanceof ApiClientError) {
    return `${err.message}${err.requestId ? ` (${requestIdLabel}: ${err.requestId})` : ''}`;
  }
  return fallback;
}
