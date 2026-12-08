import { createBrowserRouter, RouterProvider } from 'react-router'
import { Layout } from './components/Layout'
import { Dashboard } from './pages/Dashboard'
import { ForgotPassword } from './pages/ForgotPassword'
import { Login } from './pages/Login'
import { NotFound } from './pages/NotFound'
import { ResetPassword } from './pages/ResetPassword'

const router = createBrowserRouter([
  { path: '/auth/login', element: <Login /> },
  { path: '/auth/password', element: <ForgotPassword /> },
  { path: '/auth/password/reset/:token', element: <ResetPassword /> },
  { path: '/auth/*', element: <Login /> },
  {
    element: <Layout />,
    children: [
      { index: true, element: <Dashboard /> },
      { path: '*', element: <NotFound /> },
    ],
  },
])

export default function App() {
  return <RouterProvider router={router} />
}
