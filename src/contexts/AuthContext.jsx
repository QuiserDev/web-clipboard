import React, { createContext, useContext, useEffect, useState } from 'react'
import api, { onSessionExpired, setSessionToken } from '../api/client'

const AuthContext = createContext()

export function useAuth() {
  return useContext(AuthContext)
}

export function AuthProvider({ children }) {
  const [user, setUser] = useState(null)
  const [loading, setLoading] = useState(true)
  const [restoreFailed, setRestoreFailed] = useState(false)

  function clearSession() {
    setSessionToken(null)
    setUser(null)
  }

  function logout() {
    // Capture this token before clearing Axios defaults, even if offline.
    if (localStorage.getItem('token')) api.post('/api/auth/logout').catch(() => {})
    clearSession()
  }

  useEffect(() => {
    const unsubscribe = onSessionExpired(clearSession)
    const token = localStorage.getItem('token')
    if (!token) {
      setLoading(false)
      return unsubscribe
    }

    const controller = new AbortController()
    const { signal } = controller
    setSessionToken(token)
    api.get('/api/auth/me', { signal })
      .then(({ data }) => {
        if (!signal.aborted) setUser(data.user)
      })
      .catch(() => {
        // The interceptor clears expired credentials. Preserve them on network errors.
        if (!signal.aborted && localStorage.getItem('token')) setRestoreFailed(true)
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return () => {
      controller.abort()
      unsubscribe()
    }
  }, [])

  async function authenticate(action, fields, fallback) {
    try {
      const { data } = await api.post(`/api/auth/${action}`, fields)
      setSessionToken(data.token)
      setUser(data.user)
      return { success: true }
    } catch (error) {
      return { success: false, error: error.response?.data?.message || fallback }
    }
  }

  async function changePassword(currentPassword, newPassword) {
    try {
      await api.post('/api/auth/change-password', { currentPassword, newPassword })
      clearSession()
      return { success: true }
    } catch (error) {
      return { success: false, error: error.response?.data?.message || '修改密码失败' }
    }
  }

  const value = {
    user, loading, restoreFailed, logout, changePassword,
    login: (email, password) => authenticate('login', { email, password }, '登录失败'),
    register: (email, password, name) => authenticate('register', { email, password, name }, '注册失败')
  }
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
