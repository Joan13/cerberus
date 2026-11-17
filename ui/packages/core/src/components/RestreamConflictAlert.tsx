import React from "react";

interface RestreamConflictAlertProps {
  conflict: boolean;
  message?: string;
}

export const RestreamConflictAlert: React.FC<RestreamConflictAlertProps> = ({
  conflict,
  message,
}) => {
  if (!conflict) return null;

  return (
    <div className="conflict-alert" role="alert">
      <span className="alert-icon">⚠️</span>
      <div className="alert-content">
        <strong>Restream Conflict Detected</strong>
        <p>
          {message ||
            "The specified slug path or port is already in use by another active restream stream."}
        </p>
      </div>
    </div>
  );
};
