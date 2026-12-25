// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api, ApiClientError } from '$lib/api/client';
import type { Collection } from '$lib/api/types';
import CalendarGridView from './CalendarGridView.svelte';
import { calendarRange, moveEventToDay } from './calendar';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      get: vi.fn(),
      post: vi.fn(),
      put: vi.fn(),
    },
  };
});

const bookingsCollection: Collection = {
  id: 'bookings',
  label: 'Bookings',
  title_field: 'title',
  views: {
    calendar: {
      id: 'bookings',
      label: 'Bookings',
      starts_at: 'starts_at',
      ends_at: 'ends_at',
      resource_field: 'room',
      title_field: 'title',
    },
  },
  fields: [
    { id: 'title', label: 'Title', kind: 'text' },
    { id: 'starts_at', label: 'Starts At', kind: 'datetime' },
    { id: 'ends_at', label: 'Ends At', kind: 'datetime' },
    { id: 'room', label: 'Room', kind: 'select', options: ['A', 'B'] },
    { id: 'status', label: 'Status', kind: 'select', options: ['confirmed', 'pending'] },
  ],
};

describe('calendar helpers', () => {
  it('computes day/week/month spans and preserves duration when moving day', () => {
    const week = calendarRange(new Date('2026-12-16T00:00:00Z'), 'week');
    expect(week.days).toHaveLength(7);

    const moved = moveEventToDay(
      { id: 'b1', starts_at: '2026-12-14T09:00:00Z', ends_at: '2026-12-14T10:30:00Z' },
      bookingsCollection.views!.calendar!,
      '2026-12-15'
    );
    expect(moved).toEqual({
      startsAt: '2026-12-15T09:00:00.000Z',
      endsAt: '2026-12-15T10:30:00.000Z',
    });
  });
});

describe('CalendarGridView', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.put).mockReset();
  });

  it('fetches /calendar and reverts + shows request_id on 409 conflict drop', async () => {
    const today = new Date();
    const todayStr = today.toISOString().slice(0, 10);
    const tomorrow = new Date(today.getTime() + 86400_000);
    // Pick a target day inside the same week so both cells are rendered in week mode.
    const weekday = (today.getUTCDay() + 6) % 7;
    const altDate = weekday < 6 ? tomorrow : new Date(today.getTime() - 86400_000);
    const altStr = altDate.toISOString().slice(0, 10);

    vi.mocked(api.get).mockResolvedValue({
      data: [
        {
          id: 'b1',
          title: 'Session 1',
          starts_at: `${todayStr}T09:00:00Z`,
          ends_at: `${todayStr}T10:00:00Z`,
          room: 'A',
          version: 3,
        },
      ],
    });
    vi.mocked(api.put).mockRejectedValue(
      new ApiClientError({ code: 'calendar_conflict', message: 'overlaps', request_id: 'req-cal-409' }, 409)
    );

    const { container } = render(CalendarGridView, {
      props: {
        collection: bookingsCollection,
        endpoint: '/api/v1/admin/content/bookings',
        onOpenRecord: vi.fn(),
      },
    });

    await waitFor(() => {
      expect(container.querySelector('[data-calendar-event="b1"]')).toBeTruthy();
    });

    const card = container.querySelector('[data-calendar-event="b1"]')!;
    const targetDayCell = container.querySelector(`[data-calendar-day="${altStr}"]`)!;
    await fireEvent.dragStart(card);
    await fireEvent.drop(targetDayCell);

    await waitFor(() => {
      const errBanner = container.querySelector('[data-calendar-error="true"]');
      expect(errBanner?.textContent).toContain('req-cal-409');
    });

    // Event is reverted to its original day cell.
    expect(container.querySelector(`[data-calendar-day="${todayStr}"] [data-calendar-event="b1"]`)).toBeTruthy();
  });

  it('filters events by status pills and switches to staff/resource lanes with cross-lane drop', async () => {
    const todayStr = new Date().toISOString().slice(0, 10);
    vi.mocked(api.get).mockResolvedValue({
      data: [
        { id: 'b1', title: 'Alpha', starts_at: `${todayStr}T09:00:00Z`, ends_at: `${todayStr}T10:00:00Z`, room: 'A', status: 'confirmed', version: 1 },
        { id: 'b2', title: 'Beta', starts_at: `${todayStr}T11:00:00Z`, ends_at: `${todayStr}T12:00:00Z`, room: 'B', status: 'pending', version: 1 },
      ],
    });
    vi.mocked(api.put).mockResolvedValue({ data: { id: 'b1' } });

    const { container, getByRole } = render(CalendarGridView, {
      props: {
        collection: bookingsCollection,
        endpoint: '/api/v1/admin/content/bookings',
        onOpenRecord: vi.fn(),
      },
    });

    await waitFor(() => expect(container.querySelector('[data-calendar-event="b1"]')).toBeTruthy());

    // Filter by status = pending
    await fireEvent.click(getByRole('button', { name: /pending/i }));
    expect(container.querySelector('[data-calendar-event="b1"]')).toBeNull();
    expect(container.querySelector('[data-calendar-event="b2"]')).toBeTruthy();

    // Reset filter and switch to lanes
    await fireEvent.click(getByRole('button', { name: /All statuses/ }));
    await fireEvent.click(getByRole('button', { name: 'Lanes' }));

    await waitFor(() => expect(container.querySelector(`[data-calendar-lane="A"][data-calendar-day="${todayStr}"] [data-calendar-event="b1"]`)).toBeTruthy());

    // Drag Alpha from lane A to lane B on same day
    const card = container.querySelector('[data-calendar-event="b1"]')!;
    const laneBCell = container.querySelector(`[data-calendar-lane="B"][data-calendar-day="${todayStr}"]`)!;
    await fireEvent.dragStart(card);
    await fireEvent.drop(laneBCell);

    await waitFor(() => {
      expect(api.put).toHaveBeenCalledWith(
        '/api/v1/admin/content/bookings/b1',
        expect.objectContaining({ room: 'B' }),
        expect.any(Object)
      );
    });
  });
});
