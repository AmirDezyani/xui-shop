// The router instance is exported so the API layer can navigate on
// 401 from outside React (main.tsx wires it into the QueryClient).
import { createBrowserRouter } from "react-router";
import { Layout } from "./components/Layout";
import { Configs } from "./pages/Configs";
import { Login } from "./pages/Login";
import { Networks } from "./pages/Networks";
import { Orders } from "./pages/Orders";
import { Overview } from "./pages/Overview";
import { Plans } from "./pages/Plans";
import { Settings } from "./pages/Settings";
import { Users } from "./pages/Users";

export const router = createBrowserRouter([
  { path: "/login", element: <Login /> },
  {
    path: "/",
    element: <Layout />,
    children: [
      { index: true, element: <Overview /> },
      { path: "settings", element: <Settings /> },
      { path: "networks", element: <Networks /> },
      { path: "plans", element: <Plans /> },
      { path: "users", element: <Users /> },
      { path: "orders", element: <Orders /> },
      { path: "configs", element: <Configs /> },
    ],
  },
]);
