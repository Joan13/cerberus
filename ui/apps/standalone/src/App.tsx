import { AuthProvider } from "./context/AuthContext";
import { LoginGuard } from "./components/LoginGuard";
import { ShellLayout } from "./components/ShellLayout";

function App() {
  return (
    <AuthProvider>
      <LoginGuard>
        <ShellLayout />
      </LoginGuard>
    </AuthProvider>
  );
}

export default App;
