package middleware

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		var tokenString string

		authHeader := c.GetHeader("Authorization")
		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.ToLower(parts[0]) == "bearer" {
				tokenString = parts[1]
			}
		}

		if tokenString == "" {
			cookie, err := c.Cookie("access_token")
			if err == nil && cookie != "" {
				tokenString = cookie
			}
		}

		if tokenString == "" {
			tokenString = c.Query("token")
		}

		if tokenString == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authorization header or access_token cookie required"})
			c.Abort()
			return
		}

		algo := os.Getenv("JWT_ALG")
		if algo == "" {
			algo = "HS256" // default
		}

		var token *jwt.Token
		var err error

		switch algo {
		case "HS256", "HS384", "HS512":

			secret := os.Getenv("JWT_SECRET")
			if secret == "" {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "JWT_SECRET not configured"})
				c.Abort()
				return
			}
			token, err = jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
				if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
				}
				return []byte(secret), nil
			})

		case "RS256", "RS384", "RS512":
			pubKeyPath := os.Getenv("JWT_PUBLIC_KEY_PATH")
			if pubKeyPath == "" {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "JWT_PUBLIC_KEY_PATH not configured"})
				c.Abort()
				return
			}
			pubKeyBytes, readErr := os.ReadFile(pubKeyPath)
			if readErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read public key"})
				c.Abort()
				return
			}
			pubKey, parseErr := jwt.ParseRSAPublicKeyFromPEM(pubKeyBytes)
			if parseErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid public key format"})
				c.Abort()
				return
			}
			token, err = jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
				if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
				}
				return pubKey, nil
			})

		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "unsupported JWT algorithm"})
			c.Abort()
			return
		}

		if err != nil || !token.Valid {
			log.Printf("❌ [AUTH ERROR] Token validation failed. Error: %v, Valid: %v", err, token != nil && token.Valid)
			if len(tokenString) > 20 {
				log.Printf("🔍 [AUTH DEBUG] Token start: %s...", tokenString[:20])
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			c.Abort()
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid token claims"})
			c.Abort()
			return
		}

		if expectedIss := os.Getenv("JWT_ISSUER"); expectedIss != "" {
			if iss, ok := claims["iss"].(string); !ok || iss != expectedIss {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "token issued by unknown service"})
				c.Abort()
				return
			}
		}

		const nameIdentifierKey = "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/nameidentifier"

		userIDRaw, ok := claims[nameIdentifierKey]
		if !ok {

			if sub, exists := claims["sub"]; exists {
				userIDRaw = sub
			} else if uid, exists := claims["user_id"]; exists {
				userIDRaw = uid
			} else {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "user_id claim missing"})
				c.Abort()
				return
			}
		}

		var userID uuid.UUID
		switch v := userIDRaw.(type) {
		case string:
			userID, err = uuid.Parse(v)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user_id format"})
				c.Abort()
				return
			}
		case float64:
			userID, err = uuid.Parse(fmt.Sprintf("%.0f", v))
			if err != nil {

				c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid user_id format (not a valid UUID string)"})
				c.Abort()
				return
			}
		case uuid.UUID:
			userID = v
		default:
			c.JSON(http.StatusUnauthorized, gin.H{"error": "user_id must be string or uuid"})
			c.Abort()
			return
		}

		c.Set("user_id", userID)
		c.Next()
	}
}
