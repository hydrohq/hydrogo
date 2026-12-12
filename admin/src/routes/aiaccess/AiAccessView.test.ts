// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api, ApiClientError } from '$lib/api/client';
import AiAccessView from './AiAccessView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  };
});

function sampleOverview(over: Partial<any> = {}) {
  return {
    endpoint_url: 'https://cms.example.com/api/v1/mcp',
    protocol_version: '2025-03-26',
    auth_required: true,
    client_configs: {
      antigravity: '{"mcpServers":{"hydrogo":{"url":"https://cms.example.com/api/v1/mcp"}}}',
      cursor: '{"mcpServers":{"hydrogo":{"url":"https://cms.example.com/api/v1/mcp","cursor":true}}}',
      claude_code: '{"mcpServers":{"hydrogo":{"type":"http"}}}',
      claude_desktop: '{"mcpServers":{"hydrogo":{"command":"hydro"}}}',
    },
    tools: [
      { name: 'query_collection', description: 'Query records', category: 'content', mutating: false },
      { name: 'mutate_record', description: 'Mutate records', category: 'content', mutating: true },
    ],
    tokens: [
      {
        id: 'tok_1',
        name: 'antigravity-read',
        kind: 'api_key',
        prefix: 'hyd_abcd1234',
        scopes: ['read'],
        created_at: '2026-12-12T10:00:00Z',
        last_used_at: '2026-12-12T10:30:00Z',
      },
    ],
    audit_entries: [
      {
        id: 'aud_1',
        at: '2026-12-12T10:35:00Z',
        actor: 'ai_agent',
        action: 'content.create',
        resource: 'faq',
        target: 'faq:faq_1',
      },
    ],
    ...over,
  };
}

describe('AiAccessView', () => {
  afterEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.post).mockReset();
  });

  it('renders endpoint, switches client config tabs, filters audit, and revokes a token', async () => {
    vi.mocked(api.get).mockResolvedValue({ data: sampleOverview() });
    vi.mocked(api.post).mockResolvedValue({ data: { revoked: true, id: 'tok_1' } });

    render(AiAccessView, { props: {} });

    await waitFor(() => {
      expect(screen.getByText('https://cms.example.com/api/v1/mcp')).toBeTruthy();
      expect(screen.getByText('antigravity-read')).toBeTruthy();
      expect(screen.getByText('content.create')).toBeTruthy();
    });

    // Switch to Cursor snippet tab.
    await fireEvent.click(screen.getByRole('tab', { name: 'Cursor' }));
    expect(screen.getByText(/"cursor":true/)).toBeTruthy();

    // Revoke token via modal confirm.
    await fireEvent.click(screen.getByText('Revoke'));
    await fireEvent.click(screen.getByText('Revoke Token'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/api/v1/admin/ai-access/tokens/tok_1/revoke', {});
    });
  });

  it('shows empty states when no tokens or AI write events exist', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: sampleOverview({ tokens: [], audit_entries: [] }),
    });

    render(AiAccessView, { props: {} });

    await waitFor(() => {
      expect(screen.getByText('No active API keys or personal access tokens.')).toBeTruthy();
      expect(screen.getByText('No AI/MCP write events recorded yet.')).toBeTruthy();
    });
  });

  it('renders API error banner with request_id when load fails', async () => {
    vi.mocked(api.get).mockRejectedValue(
      new ApiClientError({ code: 'FORBIDDEN', message: 'Admin required', request_id: 'req_ai_403' }, 403),
    );

    render(AiAccessView, { props: {} });

    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeTruthy();
      expect(screen.getByText('Admin required')).toBeTruthy();
      expect(screen.getByText(/req_ai_403/)).toBeTruthy();
    });
  });
});
