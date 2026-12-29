import axios from "axios";
import { getToken } from "./session";

const baseURL = process.env.NEXT_PUBLIC_API_URL || "https://ticket-booking-backend-sha-1f8a0eb.onrender.com/api/v1"; 
console.log("API BASE URL:", baseURL);

export const publicApi = axios.create({ baseURL, timeout: 60000 });
export const api = axios.create({ baseURL, timeout: 60000 });
api.interceptors.request.use(async (config) => {
  const token = await getToken();
  if (token) config.headers.Authorization = `Bearer ${token}`;
  return config;
});
