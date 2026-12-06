// HTTP client for the Go API. Attaches the Firebase ID token automatically.
import * as progress from './progress.js';
const host = location.hostname;
export const API_BASE =
  host.endsWith('github.io') ? 'https://betelite-alvn.onrender.com' : '';

let tokenProvider = async () => null;
export function setTokenProvider(fn) { tokenProvider = fn; }
export const currentToken = () => tokenProvider();

export class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

// Requests still waiting for an answer, so an app update never reloads the
// page in the middle of a withdrawal, payment or upload.
let inflight = 0;
export const requestsInFlight = () => inflight;

export async function api(method, path, body, opts = {}) {
  inflight++;
  try { return await callApi(method, path, body, opts); } finally { inflight--; }
}

async function callApi(method, path, body, { form = false, raw = false, quiet = false } = {}) {
  if (!quiet) progress.start();
  try {
    return await request(method, path, body, { form, raw });
  } finally {
    if (!quiet) progress.done();
  }
}

async function request(method, path, body, { form, raw }) {
  const headers = {};
  const token = await tokenProvider();
  if (token) headers.Authorization = 'Bearer ' + token;
  let payload;
  if (body !== undefined) {
    if (form) payload = body; // FormData: browser sets the boundary
    else { headers['Content-Type'] = 'application/json'; payload = JSON.stringify(body); }
  }
  let res;
  try {
    res = await fetch(API_BASE + '/api' + path, { method, headers, body: payload });
  } catch {
    throw new ApiError(0, "You're offline. Check your connection and try again.");
  }
  if (raw) return res;
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && data.signedOut) document.dispatchEvent(new CustomEvent('force-signout'));
  if (!res.ok) throw new ApiError(res.status, data.error || 'Something went wrong. Please try again.');
  return data;
}

export const get = (p) => api('GET', p);
export const quietGet = (p) => api('GET', p, undefined, { quiet: true });
export const quietPost = (p, b = {}) => api('POST', p, b, { quiet: true });
export const post = (p, b = {}) => api('POST', p, b);
export const put = (p, b = {}) => api('PUT', p, b);
export const del = (p) => api('DELETE', p);
export const upload = (p, formData) => api('POST', p, formData, { form: true });
