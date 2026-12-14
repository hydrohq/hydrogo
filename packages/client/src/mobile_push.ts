export type MobileLoginInput = {
  email: string;
  password: string;
  mfa_code?: string;
  device_id: string;
  device_name?: string;
  platform: string;
};

export type MobileTokenPair = {
  access_token: string;
  refresh_token: string;
  token_type: "Bearer";
  expires_in: number;
  expires_at: string;
};

export type PushDevicePlatform = "fcm" | "apns" | "webpush";

export type PushDeviceRegistrationInput = {
  platform: PushDevicePlatform;
  token: string;
  device_name?: string;
  keys?: Record<string, unknown>;
};

export type PushDeviceRecord = {
  id: string;
  tenant_id?: string;
  principal_type: "staff" | "member" | string;
  principal_id: string;
  platform: PushDevicePlatform | string;
  token?: string;
  device_name?: string;
  last_seen_at: string;
  created_at: string;
};

export type ClientRequester = <T>(
  path: string,
  init?: RequestInit,
  signal?: AbortSignal,
) => Promise<T>;

export function createMobileAuthService(req: ClientRequester) {
  return {
    loginMobile: (input: MobileLoginInput, signal?: AbortSignal): Promise<MobileTokenPair> =>
      req<MobileTokenPair>(
        "/api/v1/auth/mobile/login",
        {
          method: "POST",
          credentials: "omit",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(input),
        },
        signal,
      ),
    refresh: (refreshToken: string, signal?: AbortSignal): Promise<MobileTokenPair> => {
      if (!refreshToken.trim()) throw new RangeError("refreshToken is required");
      return req<MobileTokenPair>(
        "/api/v1/auth/mobile/refresh",
        {
          method: "POST",
          credentials: "omit",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ refresh_token: refreshToken }),
        },
        signal,
      );
    },
    logoutMobile: async (
      accessToken: string,
      deviceId?: string,
      signal?: AbortSignal,
    ): Promise<void> => {
      if (!accessToken.trim()) throw new RangeError("accessToken is required");
      const init: RequestInit = {
        method: "POST",
        credentials: "omit",
        headers: {
          Authorization: `Bearer ${accessToken}`,
          ...(deviceId ? { "Content-Type": "application/json" } : {}),
        },
        ...(deviceId ? { body: JSON.stringify({ device_id: deviceId }) } : {}),
      };
      await req<void>("/api/v1/auth/mobile/logout", init, signal);
    },
  };
}

export function createPushService(req: ClientRequester) {
  const bearerHeaders = (accessToken: string, jsonBody = false): Record<string, string> => {
    if (!accessToken.trim()) throw new RangeError("accessToken is required");
    return jsonBody
      ? { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" }
      : { Authorization: `Bearer ${accessToken}` };
  };
  return {
    registerDevice: async (
      accessToken: string,
      input: PushDeviceRegistrationInput,
      signal?: AbortSignal,
    ): Promise<PushDeviceRecord> => {
      const res = await req<{ data: { device: PushDeviceRecord } }>(
        "/api/v1/push/devices",
        {
          method: "POST",
          credentials: "omit",
          headers: bearerHeaders(accessToken, true),
          body: JSON.stringify(input),
        },
        signal,
      );
      return res.data.device;
    },
    listDevices: async (accessToken: string, signal?: AbortSignal): Promise<PushDeviceRecord[]> => {
      const res = await req<{ data: { devices: PushDeviceRecord[] } }>(
        "/api/v1/push/devices",
        {
          credentials: "omit",
          headers: bearerHeaders(accessToken),
        },
        signal,
      );
      return res.data.devices;
    },
    unregisterDevice: async (
      accessToken: string,
      deviceId: string,
      signal?: AbortSignal,
    ): Promise<void> => {
      if (!deviceId.trim()) throw new RangeError("deviceId is required");
      await req<void>(
        `/api/v1/push/devices/${encodeURIComponent(deviceId)}`,
        {
          method: "DELETE",
          credentials: "omit",
          headers: bearerHeaders(accessToken),
        },
        signal,
      );
    },
  };
}
