import type { DemoState } from './seedData';
import type { DemoHandlerResult } from './erpMockHandlers';

interface DemoNote {
  id: string;
  collection_id: string;
  record_id: string;
  author_actor: string;
  body: string;
  mentions?: string[];
  pinned: boolean;
  assignee_id?: string;
  due_at?: string;
  completed_at?: string;
  created_at: string;
  updated_at: string;
}

const dayIso = (offsetDays: number, hour = 10) => {
  const d = new Date();
  d.setDate(d.getDate() + offsetDays);
  d.setHours(hour, 0, 0, 0);
  return d.toISOString();
};

const demoNotes: DemoNote[] = [
  {
    id: 'note_demo_1',
    collection_id: 'invoices',
    record_id: 'inv_001',
    author_actor: 'finance@demo.hydrogo.local',
    body: 'Confirm wire transfer receipt with @accounting before marking invoice paid.',
    mentions: ['accounting'],
    pinned: true,
    assignee_id: 'admin@demo.hydrogo.local',
    due_at: dayIso(-1, 17),
    created_at: dayIso(-2, 11),
    updated_at: dayIso(-2, 11),
  },
  {
    id: 'note_demo_2',
    collection_id: 'appointments',
    record_id: 'apt_01',
    author_actor: 'ops@demo.hydrogo.local',
    body: 'Prepare renewal deck and pricing options before today’s client call.',
    pinned: false,
    assignee_id: 'admin@demo.hydrogo.local',
    due_at: dayIso(0, 15),
    created_at: dayIso(-1, 9),
    updated_at: dayIso(-1, 9),
  },
  {
    id: 'note_demo_3',
    collection_id: 'clients',
    record_id: 'cli_01',
    author_actor: 'sales@demo.hydrogo.local',
    body: 'Follow up on Q1 annual license expansion quote.',
    pinned: false,
    assignee_id: 'admin@demo.hydrogo.local',
    due_at: dayIso(3, 14),
    created_at: dayIso(0, 9),
    updated_at: dayIso(0, 9),
  },
  {
    id: 'note_demo_4',
    collection_id: 'invoices',
    record_id: 'inv_002',
    author_actor: 'admin@demo.hydrogo.local',
    body: 'Sent signed PDF invoice and payment instructions.',
    pinned: false,
    assignee_id: 'admin@demo.hydrogo.local',
    due_at: dayIso(-2, 12),
    completed_at: dayIso(-1, 16),
    created_at: dayIso(-3, 10),
    updated_at: dayIso(-1, 16),
  },
];

export function handleDemoTasksAndNotes(
  state: DemoState,
  path: string,
  method: string,
  payload: any,
): DemoHandlerResult {
  if (path === '/api/v1/admin/my-tasks' && method === 'GET') {
    const now = new Date();
    const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const tomorrowStart = todayStart + 86_400_000;
    const weekEnd = todayStart + 7 * 86_400_000;
    let open = 0;
    let overdue = 0;
    let dueToday = 0;
    let dueWeek = 0;
    let completed7d = 0;
    for (const n of demoNotes) {
      if (n.completed_at) {
        completed7d++;
        continue;
      }
      open++;
      if (!n.due_at) continue;
      const ms = new Date(n.due_at).getTime();
      if (ms < todayStart) overdue++;
      else if (ms < tomorrowStart) {
        dueToday++;
        dueWeek++;
      } else if (ms < weekEnd) {
        dueWeek++;
      }
    }
    return {
      handled: true,
      response: {
        data: demoNotes,
        metadata: {
          open_count: open,
          overdue_count: overdue,
          due_today_count: dueToday,
          due_week_count: dueWeek,
          completed_7d_count: completed7d,
        },
      },
    };
  }

  // Demo calendar endpoint for swimlane/status preview
  const calMatch = path.match(/^\/api\/v1\/admin\/content\/([^/]+)\/calendar$/);
  if (calMatch && method === 'GET') {
    const typeId = calMatch[1];
    const records = (state.content as Record<string, any[]>)?.[typeId] ?? [];
    return { handled: true, response: { data: records } };
  }

  // Demo related records endpoint for relation network mini-graph preview
  const relMatch = path.match(/^\/api\/v1\/admin\/content\/([^/]+)\/([^/]+)\/related(?:\/([^/]+))?$/);
  if (relMatch && method === 'GET') {
    const [, typeId, , tabId] = relMatch;
    const map = (state.content as Record<string, any[]>) ?? {};
    const invoices = map.invoices ?? [];
    const appointments = map.appointments ?? [];
    if (!tabId) {
      if (typeId === 'invoices') {
        return {
          handled: true,
          response: {
            data: [
              { id: 'invoices', label: 'Amendments', collection: 'invoices', field: 'amended_from', count: invoices.length },
              { id: 'appointments', label: 'Appointments', collection: 'appointments', field: 'client_name', count: appointments.length },
            ],
          },
        };
      }
      return { handled: true, response: { data: [] } };
    }
    const rows = tabId === 'appointments' ? appointments : invoices;
    return { handled: true, response: { data: rows, metadata: { has_more: false } } };
  }

  const noteMatch = path.match(/^\/api\/v1\/admin\/content\/([^/]+)\/([^/]+)\/notes(?:\/([^/]+))?$/);
  if (noteMatch) {
    const [, col, recId, noteId] = noteMatch;
    if (method === 'GET' && !noteId) {
      const items = demoNotes.filter((n) => n.collection_id === col && n.record_id === recId);
      return { handled: true, response: { data: items.length ? items : demoNotes.slice(0, 2) } };
    }
    if (method === 'POST' && !noteId) {
      const now = new Date().toISOString();
      const created: DemoNote = {
        id: `note_demo_${Date.now()}`,
        collection_id: col,
        record_id: recId,
        author_actor: 'admin@demo.hydrogo.local',
        body: String(payload?.body ?? ''),
        pinned: Boolean(payload?.pinned),
        assignee_id: payload?.assignee_id || undefined,
        due_at: payload?.due_at || undefined,
        created_at: now,
        updated_at: now,
      };
      demoNotes.unshift(created);
      return { handled: true, response: { data: created } };
    }
    if (method === 'PATCH' && noteId) {
      const target = demoNotes.find((n) => n.id === noteId);
      if (target) {
        if (typeof payload?.completed === 'boolean') {
          target.completed_at = payload.completed ? new Date().toISOString() : undefined;
        }
        if (typeof payload?.pinned === 'boolean') target.pinned = payload.pinned;
        if (typeof payload?.body === 'string') target.body = payload.body;
        target.updated_at = new Date().toISOString();
        return { handled: true, response: { data: target } };
      }
      return { handled: true, response: { data: { id: noteId } } };
    }
    if (method === 'DELETE' && noteId) {
      const idx = demoNotes.findIndex((n) => n.id === noteId);
      if (idx >= 0) demoNotes.splice(idx, 1);
      return { handled: true, response: {} };
    }
  }

  const commMatch = path.match(/^\/api\/v1\/admin\/content\/([^/]+)\/([^/]+)\/communications$/);
  if (commMatch && method === 'GET') {
    return {
      handled: true,
      response: {
        data: [
          {
            id: 'comm_demo_1',
            channel: 'email',
            status: 'sent',
            recipient_masked: 'a***@northwind.example',
            subject: 'Invoice confirmation',
            attempts: 1,
            timestamp: dayIso(0, 9),
            can_retry: false,
          },
        ],
      },
    };
  }

  return { handled: false };
}
