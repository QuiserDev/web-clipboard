import React from 'react'
import { BrowserRouter as Router, Routes, Route, Navigate } from 'react-router-dom'
import Header from './components/Header'
import Login from './components/Login'
import Register from './components/Register'
import Dashboard from './components/Dashboard'
import TerminalGuide from './components/TerminalGuide'
import ChangePassword from './components/ChangePassword'
import ViewAllItems from './components/clipboards/ViewAllItems'
import { AuthProvider, useAuth } from './contexts/AuthContext'

function App() {
  return (
    <AuthProvider>
      <Router>
        <AppContent />
      </Router>
    </AuthProvider>
  )
}

function AppContent() {
  const { user, loading, restoreFailed } = useAuth()

  if (restoreFailed) {
    return (
      <div className="error" role="alert">
        暂时无法验证登录状态。{' '}
        <button className="btn btn-secondary" onClick={() => window.location.reload()}>重试</button>
      </div>
    )
  }

  if (loading) {
    return (
      <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh' }}>
        <div>加载中...</div>
      </div>
    )
  }

  return (
    <>
      <Header />
      <Routes>
        <Route path="/terminal" element={<TerminalGuide />} />
        <Route 
          path="/login" 
          element={!user ? <Login /> : <Navigate to="/dashboard" />} 
        />
        <Route 
          path="/register" 
          element={!user ? <Register /> : <Navigate to="/dashboard" />} 
        />
        <Route 
          path="/change-password" 
          element={user ? <ChangePassword /> : <Navigate to="/login" />} 
        />
        <Route 
          path="/dashboard" 
          element={user ? <Dashboard /> : <Navigate to="/login" />} 
        />
        <Route 
          path="/view-all/:type" 
          element={user ? <ViewAllItems /> : <Navigate to="/login" />} 
        />
        <Route path="*" element={<Navigate replace to={user ? '/dashboard' : '/login'} />} />
      </Routes>
    </>
  )
}

export default App
