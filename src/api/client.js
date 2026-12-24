import axios from 'axios'

const api = axios.create()

// Keep credentials scoped to this application's requests, not axios globally.
export function setSessionToken(token) {
  if (token) {
    localStorage.setItem('token', token)
    api.defaults.headers.common.Authorization = `Bearer ${token}`
  } else {
    localStorage.removeItem('token')
    delete api.defaults.headers.common.Authorization
  }
}

export function onSessionExpired(logout) {
  const id = api.interceptors.response.use(undefined, error => {
    const sent = error.config?.headers?.Authorization
    // A late response from a previous session must not sign out the new one.
    if (sent && sent === api.defaults.headers.common.Authorization &&
        [401, 403].includes(error.response?.status)) logout()
    return Promise.reject(error)
  })
  return () => api.interceptors.response.eject(id)
}

export default api
